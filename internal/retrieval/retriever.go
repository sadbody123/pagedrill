package retrieval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/store"
)

const rrfK = 60.0

type RankedHit struct {
	UnitID string
	Score  float64
}
type VectorSearcher interface {
	Search(context.Context, string, string, int) ([]RankedHit, error)
}

type Retriever struct {
	store   *store.Store
	mu      sync.RWMutex
	vectors VectorSearcher
}

func New(database *store.Store, vectors VectorSearcher) *Retriever {
	return &Retriever{store: database, vectors: vectors}
}

func (r *Retriever) SetVectorSearcher(vectors VectorSearcher) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.vectors = vectors
}

func (r *Retriever) Retrieve(ctx context.Context, libraryID, query string, topK, minimumUnits int) (domain.RetrievalResult, error) {
	if topK <= 0 {
		topK = 20
	}
	if minimumUnits <= 0 {
		minimumUnits = 4
	}
	tokens := tokenize(query)
	ftsQuery := buildFTSQuery(tokens)
	var lexical []store.SearchHit
	var err error
	if ftsQuery != "" {
		lexical, err = r.store.SearchFTS(ctx, libraryID, ftsQuery, topK*2)
		if err != nil {
			return domain.RetrievalResult{}, err
		}
	}
	scores := map[string]float64{}
	source := map[string]store.SearchHit{}
	for rank, hit := range lexical {
		scores[hit.UnitID] += 1 / (rrfK + float64(rank+1))
		source[hit.UnitID] = hit
	}
	r.mu.RLock()
	vectors := r.vectors
	r.mu.RUnlock()
	if vectors != nil {
		vectorHits, vectorErr := vectors.Search(ctx, libraryID, query, topK*2)
		if vectorErr == nil {
			ids := make([]string, 0, len(vectorHits))
			for _, hit := range vectorHits {
				scores[hit.UnitID] += 1 / (rrfK + float64(len(ids)+1))
				ids = append(ids, hit.UnitID)
			}
			missing, loadErr := r.store.ContentUnitsByIDs(ctx, ids)
			if loadErr != nil {
				return domain.RetrievalResult{}, loadErr
			}
			for id, hit := range missing {
				source[id] = hit
			}
		}
	}
	type pair struct {
		id    string
		score float64
	}
	pairs := make([]pair, 0, len(scores))
	for id, score := range scores {
		if _, ok := source[id]; ok {
			pairs = append(pairs, pair{id, score})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].score == pairs[j].score {
			return pairs[i].id < pairs[j].id
		}
		return pairs[i].score > pairs[j].score
	})
	if len(pairs) > topK {
		pairs = pairs[:topK]
	}
	maxScore := 0.0
	if len(pairs) > 0 {
		maxScore = pairs[0].score
	}
	result := domain.RetrievalResult{}
	for _, item := range pairs {
		hit := source[item.id]
		excerpt := truncate(hit.Body, 1200)
		digest := sha256.Sum256([]byte(excerpt))
		score := 0.0
		if maxScore > 0 {
			score = item.score / maxScore
		}
		result.Evidence = append(result.Evidence, domain.EvidenceRef{DocumentID: hit.DocumentID, ContentUnitID: hit.UnitID, DocumentTitle: hit.DocumentTitle, Heading: hit.Heading, Locator: hit.Locator, Excerpt: excerpt, ExcerptHash: hex.EncodeToString(digest[:]), AssetPath: hit.AssetPath, Score: math.Round(score*1e6) / 1e6})
	}
	result.Coverage = coverage(query, tokens, result.Evidence, minimumUnits)
	return result, nil
}

var latinPattern = regexp.MustCompile(`[a-z0-9][a-z0-9_+.-]*`)
var chinesePattern = regexp.MustCompile(`[\p{Han}]+`)

func tokenize(text string) []string {
	lower := strings.ToLower(text)
	result := latinPattern.FindAllString(lower, -1)
	for _, sequence := range chinesePattern.FindAllString(lower, -1) {
		runes := []rune(sequence)
		if len(runes) <= 2 {
			result = append(result, sequence)
			continue
		}
		for index := 0; index < len(runes)-1; index++ {
			result = append(result, string(runes[index:index+2]))
		}
	}
	return unique(result)
}
func buildFTSQuery(tokens []string) string {
	parts := make([]string, 0, len(tokens))
	for _, token := range tokens {
		token = strings.ReplaceAll(token, `"`, `""`)
		if token != "" {
			parts = append(parts, `"`+token+`"*`)
		}
	}
	return strings.Join(parts, " OR ")
}
func coverage(query string, tokens []string, evidence []domain.EvidenceRef, minimum int) domain.CoverageReport {
	documents := map[string]bool{}
	excerpts := map[string]bool{}
	matched := map[string]bool{}
	for _, item := range evidence {
		documents[item.DocumentID] = true
		excerpts[item.ExcerptHash] = true
		body := strings.ToLower(item.Heading + " " + item.Excerpt)
		for _, token := range tokens {
			if strings.Contains(body, token) {
				matched[token] = true
			}
		}
	}
	ratio := 0.0
	if len(tokens) > 0 {
		ratio = float64(len(matched)) / float64(len(tokens))
	}
	ratio = math.Round(ratio*1e4) / 1e4
	supported := len(evidence) >= minimum && len(excerpts) >= minimum && len(documents) > 0 && ratio >= 0.20
	reason := "insufficient_grounded_evidence"
	if supported {
		reason = "ok"
	}
	return domain.CoverageReport{Query: query, Supported: supported, EvidenceUnitCount: len(evidence), UniqueEvidenceCount: len(excerpts), DocumentCount: len(documents), MinimumUnits: minimum, QueryTokenCoverage: ratio, Reason: reason}
}
func unique(values []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}
func truncate(value string, max int) string {
	if utf8.RuneCountInString(value) <= max {
		return value
	}
	runes := []rune(value)
	return string(runes[:max])
}
