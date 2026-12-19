package tools

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"mcp/internal/models"
	"mcp/internal/utils"

	"github.com/adrg/frontmatter"
	"github.com/agnivade/levenshtein"
	"github.com/golang-nlp/stopwords"
)

// ListAllMetadata walks all assets and returns metadata for every one.
// Returns all resources (both standards:// and workflows://).
func ListAllMetadata(finder utils.AssetsFinder) ([]ResourceMetadata, error) {
	assetPaths, err := finder.GetAllAssetPaths()
	if err != nil {
		return nil, fmt.Errorf("failed to list asset paths: %w", err)
	}

	var resources []ResourceMetadata
	for _, assetPath := range assetPaths {
		contents, err := finder.GetAssetContents(assetPath)
		if err != nil {
			return nil, fmt.Errorf("failed to read asset %s: %w", assetPath, err)
		}

		var meta models.FrontMatter
		if _, err = frontmatter.Parse(strings.NewReader(string(contents)), &meta); err != nil {
			return nil, fmt.Errorf("failed to parse frontmatter for asset %s: %w", assetPath, err)
		}

		resources = append(resources, ResourceMetadata{
			URI:         meta.URI,
			Name:        meta.Name,
			Description: meta.Description,
		})
	}

	return resources, nil
}

// similarityCutoff is the minimum normalized Levenshtein similarity required
// for a URI suggestion. The cutoff is pinned by the anchor table below so corpus
// changes cannot silently alter suggestion quality.
//
//	input URI                     commit-messages   commit-staging   verdict at 0.65
//	standards://git/commit-mesages  0.968           0.800           suggest
//	standards://git/comit           0.677           0.700           suggest both
//	standards://git/comt            0.645           0.667           suggest staging
//	standards://git/pull-requests   0.613           0.533           no suggestion
//	standards://llamas              0.484           0.467           no suggestion
//
// The 0.65 threshold rejects the invented-topic false positive while retaining
// the weaker real-typo candidate. Prefer false negatives over false positives.
const (
	similarityCutoff = 0.65
	similarURILimit  = 3
)

type uriSimilarity struct {
	metadata   ResourceMetadata
	similarity float64
}

// FindSimilarURIs returns resources in schemePrefix whose full URI is similar
// to uri according to normalized Levenshtein distance. Results are ordered by
// descending similarity and then ascending URI. At most limit resources are
// returned.
func FindSimilarURIs(finder utils.AssetsFinder, uri string, schemePrefix string, limit int) ([]ResourceMetadata, error) {
	if limit <= 0 {
		return nil, nil
	}

	resources, err := ListAllMetadata(finder)
	if err != nil {
		return nil, err
	}
	resources = filterByPrefix(resources, schemePrefix)

	query := strings.ToLower(strings.TrimSpace(uri))
	candidates := make([]uriSimilarity, 0, len(resources))
	for _, resource := range resources {
		candidate := strings.ToLower(resource.URI)
		distance := levenshtein.ComputeDistance(query, candidate)
		maxLength := max(len([]rune(query)), len([]rune(candidate)))
		if maxLength == 0 {
			continue
		}

		similarity := 1 - float64(distance)/float64(maxLength)
		if similarity < similarityCutoff {
			continue
		}

		candidates = append(candidates, uriSimilarity{
			metadata:   resource,
			similarity: similarity,
		})
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].similarity != candidates[j].similarity {
			return candidates[i].similarity > candidates[j].similarity
		}
		return candidates[i].metadata.URI < candidates[j].metadata.URI
	})

	if len(candidates) > limit {
		candidates = candidates[:limit]
	}

	similar := make([]ResourceMetadata, 0, len(candidates))
	for _, candidate := range candidates {
		similar = append(similar, candidate.metadata)
	}
	return similar, nil
}

// unknownURIError builds the error returned when a well-formed URI does not
// exist. Suggestions are restricted to the requested scheme, while the search
// and discovery tools remain the safe fallback when no close match qualifies.
func unknownURIError(
	finder utils.AssetsFinder,
	uri string,
	schemePrefix string,
	searchTool string,
	discoverTool string,
) error {
	suggestions, err := FindSimilarURIs(finder, uri, schemePrefix, similarURILimit)
	if err != nil {
		resourceType := strings.TrimSuffix(schemePrefix, "://")
		return fmt.Errorf("failed to find similar %s URIs for %q: %w", resourceType, uri, err)
	}

	message := fmt.Sprintf("unknown %s URI %q", schemePrefix, uri)
	if len(suggestions) > 0 {
		uris := make([]string, 0, len(suggestions))
		for _, suggestion := range suggestions {
			uris = append(uris, suggestion.URI)
		}
		message += fmt.Sprintf(". Did you mean: %s?", strings.Join(uris, ", "))
	}
	message += fmt.Sprintf(". Use %s or %s to find valid URIs", searchTool, discoverTool)
	return errors.New(message)
}

// GetContentsByURI returns the unmodified contents of the asset whose
// frontmatter URI exactly matches uri and starts with schemePrefix. It reports
// whether a matching resource was found.
func GetContentsByURI(finder utils.AssetsFinder, uri string, schemePrefix string) ([]byte, bool, error) {
	assetPaths, err := finder.GetAllAssetPaths()
	if err != nil {
		return nil, false, fmt.Errorf("failed to list asset paths: %w", err)
	}

	uri = strings.TrimSpace(uri)
	for _, assetPath := range assetPaths {
		contents, err := finder.GetAssetContents(assetPath)
		if err != nil {
			return nil, false, fmt.Errorf("failed to read asset %s: %w", assetPath, err)
		}

		var meta models.FrontMatter
		if _, err = frontmatter.Parse(strings.NewReader(string(contents)), &meta); err != nil {
			return nil, false, fmt.Errorf("failed to parse frontmatter for asset %s: %w", assetPath, err)
		}

		metaURI := strings.TrimSpace(meta.URI)
		if !strings.HasPrefix(metaURI, schemePrefix) {
			continue
		}
		if metaURI == uri {
			return contents, true, nil
		}
	}

	return nil, false, nil
}

// filterByPrefix filters resources to only those whose URI starts with the given prefix.
func filterByPrefix(resources []ResourceMetadata, prefix string) []ResourceMetadata {
	var filtered []ResourceMetadata
	for _, r := range resources {
		if strings.HasPrefix(r.URI, prefix) {
			filtered = append(filtered, r)
		}
	}
	return filtered
}

// stringHasAllTerms reports whether every term appears in s, case-insensitively.
func stringHasAllTerms(s string, terms []string) bool {
	sLower := strings.ToLower(s)
	for _, term := range terms {
		if !strings.Contains(sLower, strings.ToLower(term)) {
			return false
		}
	}
	return true
}

// stringHasAnyTerms reports whether any term appears in s, case-insensitively.
func stringHasAnyTerms(s string, terms []string) bool {
	sLower := strings.ToLower(s)
	for _, term := range terms {
		if strings.Contains(sLower, strings.ToLower(term)) {
			return true
		}
	}
	return false
}

// removeStopWords drops English stopwords. Comparison is case-insensitive.
func removeStopWords(terms []string) []string {
	var filtered []string
	for _, term := range terms {
		if !stopwords.IsStopWord("en", term) {
			filtered = append(filtered, term)
		}
	}
	return filtered
}

// SearchMetadata searches assets for case-insensitive matches.
// A resource matches when any query term is in the URI, name, or description,
// or when every remaining query term is in the body. Stopwords are removed.
// Only resources whose URI starts with uriPrefix are returned.
func SearchMetadata(finder utils.AssetsFinder, query string, uriPrefix string) ([]ResourceMetadata, error) {
	assetPaths, err := finder.GetAllAssetPaths()
	if err != nil {
		return nil, fmt.Errorf("failed to list asset paths: %w", err)
	}

	queryTerms := removeStopWords(strings.Fields(strings.ToLower(query)))

	var matches []ResourceMetadata
	for _, assetPath := range assetPaths {
		contents, err := finder.GetAssetContents(assetPath)
		if err != nil {
			return nil, fmt.Errorf("failed to read asset %s: %w", assetPath, err)
		}

		var meta models.FrontMatter
		body, err := frontmatter.Parse(strings.NewReader(string(contents)), &meta)
		if err != nil {
			return nil, fmt.Errorf("failed to parse frontmatter for asset %s: %w", assetPath, err)
		}

		if !strings.HasPrefix(meta.URI, uriPrefix) {
			continue
		}

		bodyLower := strings.ToLower(string(body))
		if stringHasAnyTerms(meta.URI, queryTerms) ||
			stringHasAnyTerms(meta.Name, queryTerms) ||
			stringHasAnyTerms(meta.Description, queryTerms) ||
			stringHasAllTerms(bodyLower, queryTerms) {
			matches = append(matches, ResourceMetadata{
				URI:         meta.URI,
				Name:        meta.Name,
				Description: meta.Description,
			})
		}
	}

	return matches, nil
}
