package workflow

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/model"
)

type Runner struct {
	model        model.Client
	concepts     runnablePair[ConceptInput, ConceptOutput]
	titles       runnablePair[TitleInput, TitleOutput]
	diagnostic   runnablePair[DiagnosticInput, DiagnosticOutput]
	course       runnablePair[CourseInput, CourseOutput]
	compileError error
}

type checkpointContextKey struct{}

type runnablePair[I, O any] struct {
	standard   compose.Runnable[I, O]
	checkpoint compose.Runnable[I, O]
}

type ConceptInput struct {
	Goal     string               `json:"goal"`
	Evidence []domain.EvidenceRef `json:"evidence"`
}
type ConceptOutput struct {
	Concepts []struct {
		Name            string   `json:"name"`
		Description     string   `json:"description"`
		Prerequisites   []string `json:"prerequisites"`
		EvidenceUnitIDs []string `json:"evidence_unit_ids"`
	} `json:"concepts"`
}
type TitleInput struct {
	Goal     string        `json:"goal"`
	Duration int           `json:"duration_minutes"`
	Concepts ConceptOutput `json:"concept_map"`
}
type TitleOutput struct {
	Titles []struct {
		Title  string  `json:"title"`
		Score  float64 `json:"score"`
		Reason string  `json:"reason"`
	} `json:"titles"`
}
type DiagnosticInput struct {
	Concepts     ConceptOutput        `json:"concept_map"`
	Evidence     []domain.EvidenceRef `json:"evidence"`
	MaximumItems int                  `json:"maximum_items"`
}
type DiagnosticOutput struct {
	Items []domain.AssessmentItem `json:"items"`
}
type CourseInput struct {
	Title    string               `json:"title"`
	Route    domain.LearningRoute `json:"route"`
	Concepts []domain.Concept     `json:"concepts"`
	Evidence []domain.EvidenceRef `json:"evidence"`
}
type CoursePage struct {
	Title           string   `json:"title"`
	Bullets         []string `json:"bullets"`
	ConceptIDs      []string `json:"concept_ids"`
	EvidenceUnitIDs []string `json:"evidence_unit_ids"`
}
type CourseOutput struct {
	Pages []CoursePage `json:"pages"`
}

func init() {
	schema.Register[ConceptInput]()
	schema.Register[ConceptOutput]()
	schema.Register[TitleInput]()
	schema.Register[TitleOutput]()
	schema.Register[DiagnosticInput]()
	schema.Register[DiagnosticOutput]()
	schema.Register[CourseInput]()
	schema.Register[CourseOutput]()
}

func New(client model.Client, checkpointStores ...compose.CheckPointStore) *Runner {
	runner := &Runner{model: client}
	var checkpointStore compose.CheckPointStore
	if len(checkpointStores) > 0 {
		checkpointStore = checkpointStores[0]
	}
	var errorsFound []error
	var err error
	runner.concepts, err = compileWorkflowPair("concept_map", prepareConceptInput, runner.generateConcepts, validateConceptOutput, checkpointStore)
	if err != nil {
		errorsFound = append(errorsFound, err)
	}
	runner.titles, err = compileWorkflowPair("course_titles", prepareTitleInput, runner.generateTitles, validateTitleOutput, checkpointStore)
	if err != nil {
		errorsFound = append(errorsFound, err)
	}
	runner.diagnostic, err = compileWorkflowPair("adaptive_diagnostic", prepareDiagnosticInput, runner.generateDiagnostic, validateDiagnosticOutput, checkpointStore)
	if err != nil {
		errorsFound = append(errorsFound, err)
	}
	runner.course, err = compileWorkflowPair("personalized_course", prepareCourseInput, runner.generateCourse, validateCourseOutput, checkpointStore)
	if err != nil {
		errorsFound = append(errorsFound, err)
	}
	runner.compileError = errors.Join(errorsFound...)
	return runner
}

func compileWorkflowPair[I, O any](name string, prepare func(context.Context, I) (I, error), generate func(context.Context, I) (O, error), validate func(context.Context, O) (O, error), checkpointStore compose.CheckPointStore) (runnablePair[I, O], error) {
	standard, err := buildWorkflow(name, prepare, generate, validate, nil, false)
	if err != nil {
		return runnablePair[I, O]{}, err
	}
	pair := runnablePair[I, O]{standard: standard}
	if checkpointStore != nil {
		pair.checkpoint, err = buildWorkflow(name, prepare, generate, validate, checkpointStore, true)
	}
	return pair, err
}

func buildWorkflow[I, O any](name string, prepare func(context.Context, I) (I, error), generate func(context.Context, I) (O, error), validate func(context.Context, O) (O, error), checkpointStore compose.CheckPointStore, interruptAfterGenerate bool) (compose.Runnable[I, O], error) {
	graph := compose.NewGraph[I, O]()
	if err := graph.AddLambdaNode("validate_input", compose.InvokableLambda(prepare), compose.WithNodeName(name+" input validation")); err != nil {
		return nil, err
	}
	// GenerateJSON owns the bounded generation budget, including its retries.
	// Keep the incoming context so graph/job cancellation can shorten it.
	if err := graph.AddLambdaNode("generate", compose.InvokableLambda(generate), compose.WithNodeName(name+" generation")); err != nil {
		return nil, err
	}
	if err := graph.AddLambdaNode("validate_output", compose.InvokableLambda(validate), compose.WithNodeName(name+" output validation")); err != nil {
		return nil, err
	}
	for _, edge := range [][2]string{{compose.START, "validate_input"}, {"validate_input", "generate"}, {"generate", "validate_output"}, {"validate_output", compose.END}} {
		if err := graph.AddEdge(edge[0], edge[1]); err != nil {
			return nil, err
		}
	}
	options := []compose.GraphCompileOption{compose.WithGraphName(name), compose.WithMaxRunSteps(6)}
	if checkpointStore != nil {
		options = append(options, compose.WithCheckPointStore(checkpointStore))
	}
	if interruptAfterGenerate {
		options = append(options, compose.WithInterruptAfterNodes([]string{"generate"}))
	}
	runnable, err := graph.Compile(context.Background(), options...)
	if err != nil {
		return nil, fmt.Errorf("compile %s workflow: %w", name, err)
	}
	return runnable, nil
}

func WithCheckpointID(ctx context.Context, id string) context.Context {
	if strings.TrimSpace(id) == "" {
		return ctx
	}
	return context.WithValue(ctx, checkpointContextKey{}, id)
}

func checkpointOptions(ctx context.Context, workflowName string) []compose.Option {
	id, _ := ctx.Value(checkpointContextKey{}).(string)
	if id == "" {
		return nil
	}
	return []compose.Option{compose.WithCheckPointID(id + ":" + workflowName)}
}

func invokeWorkflow[I, O any](ctx context.Context, pair runnablePair[I, O], workflowName string, input I) (O, error) {
	options := checkpointOptions(ctx, workflowName)
	if len(options) == 0 || pair.checkpoint == nil {
		return pair.standard.Invoke(ctx, input)
	}
	result, err := pair.checkpoint.Invoke(ctx, input, options...)
	if _, interrupted := compose.ExtractInterruptInfo(err); !interrupted || ctx.Err() != nil {
		return result, err
	}
	var resumeInput I
	return pair.checkpoint.Invoke(ctx, resumeInput, options...)
}

func (r *Runner) Concepts(ctx context.Context, input ConceptInput) (ConceptOutput, error) {
	if r.compileError != nil {
		return ConceptOutput{}, r.compileError
	}
	return invokeWorkflow(ctx, r.concepts, "concept_map", input)
}

func (r *Runner) Titles(ctx context.Context, input TitleInput) (TitleOutput, error) {
	if r.compileError != nil {
		return TitleOutput{}, r.compileError
	}
	return invokeWorkflow(ctx, r.titles, "course_titles", input)
}

func (r *Runner) Diagnostic(ctx context.Context, input DiagnosticInput) (DiagnosticOutput, error) {
	if r.compileError != nil {
		return DiagnosticOutput{}, r.compileError
	}
	return invokeWorkflow(ctx, r.diagnostic, "adaptive_diagnostic", input)
}

func (r *Runner) Course(ctx context.Context, input CourseInput) (CourseOutput, error) {
	if r.compileError != nil {
		return CourseOutput{}, r.compileError
	}
	return invokeWorkflow(ctx, r.course, "personalized_course", input)
}

func prepareConceptInput(_ context.Context, input ConceptInput) (ConceptInput, error) {
	input.Goal = strings.TrimSpace(input.Goal)
	if input.Goal == "" || len(input.Evidence) == 0 {
		return input, errors.New("invalid_concept_input")
	}
	return input, nil
}

func (r *Runner) generateConcepts(ctx context.Context, input ConceptInput) (ConceptOutput, error) {
	var output ConceptOutput
	err := r.model.GenerateJSON(ctx, model.Request{Task: "concept_map", Instructions: "Extract up to 12 supported concepts. Use the exact JSON field names in the schema. Prerequisites are exact concept names; evidence_unit_ids must be copied from the input content_unit_id values. Do not add unsupported facts or invented source IDs.", Schema: collectionSchema[ConceptOutput]("concepts", 1, 12), Input: input}, &output)
	return output, err
}

func validateConceptOutput(_ context.Context, output ConceptOutput) (ConceptOutput, error) {
	if len(output.Concepts) == 0 || len(output.Concepts) > 12 {
		return output, errors.New("empty_concept_map")
	}
	for _, concept := range output.Concepts {
		if strings.TrimSpace(concept.Name) == "" || len(concept.EvidenceUnitIDs) == 0 {
			return output, errors.New("invalid_concept_evidence")
		}
	}
	return output, nil
}

func prepareTitleInput(_ context.Context, input TitleInput) (TitleInput, error) {
	input.Goal = strings.TrimSpace(input.Goal)
	if input.Goal == "" || input.Duration <= 0 || len(input.Concepts.Concepts) == 0 {
		return input, errors.New("invalid_title_input")
	}
	return input, nil
}

func (r *Runner) generateTitles(ctx context.Context, input TitleInput) (TitleOutput, error) {
	var output TitleOutput
	err := r.model.GenerateJSON(ctx, model.Request{Task: "course_titles", Instructions: "Return exactly 3 concise student-facing course titles grounded in the concept map. Scores are JSON numbers from 0 to 1. Include title, score and reason for each candidate.", Schema: collectionSchema[TitleOutput]("titles", 3, 3), Input: input}, &output)
	return output, err
}

func validateTitleOutput(_ context.Context, output TitleOutput) (TitleOutput, error) {
	if len(output.Titles) != 3 {
		return output, errors.New("invalid_title_candidate_count")
	}
	for _, title := range output.Titles {
		if strings.TrimSpace(title.Title) == "" || title.Score < 0 || title.Score > 1 {
			return output, errors.New("invalid_title_candidate")
		}
	}
	return output, nil
}

func prepareDiagnosticInput(_ context.Context, input DiagnosticInput) (DiagnosticInput, error) {
	if input.MaximumItems <= 0 || input.MaximumItems > domain.MaxDiagnosticItems {
		input.MaximumItems = domain.MaxDiagnosticItems
	}
	if len(input.Concepts.Concepts) == 0 || len(input.Evidence) == 0 {
		return input, errors.New("invalid_diagnostic_input")
	}
	return input, nil
}

func (r *Runner) generateDiagnostic(ctx context.Context, input DiagnosticInput) (DiagnosticOutput, error) {
	timeout := r.model.GenerationTimeout
	if timeout == 0 {
		timeout = model.DefaultGenerationTimeout
	}
	// A semantic repair must use what remains of the original generation
	// budget, rather than receiving another full model timeout.
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	instructions := "Create evidence-grounded assessment items using the exact JSON fields in the schema. Use exact supplied concept names in concept_ids and copy content_unit_id values into evidence_refs. Single-choice answers are option letters such as A; multiple-choice answers are arrays of option letters; true_false answers are JSON booleans; numeric answers are JSON numbers; short_answer answers are strings. Confidence is generation metadata, not learner correctness. Do not add rationale or other fields outside the schema. "
	if input.MaximumItems == 1 {
		instructions += "Return exactly one practice item about a valid subset of the supplied page concepts; it need not cover every concept."
	} else {
		instructions += fmt.Sprintf("Create one question for each supplied concept in the input order, using that exact concept name as the single element of concept_ids. Do not merge or omit concepts. Every concept must appear in one to three items; return at most %d items in total.", input.MaximumItems)
	}
	names := make([]string, 0, len(input.Concepts.Concepts))
	for _, concept := range input.Concepts.Concepts {
		names = append(names, concept.Name)
	}
	request := model.Request{Task: "adaptive_diagnostic", Instructions: instructions, Schema: diagnosticSchema(input.MaximumItems, names...), Input: input}
	for attempt := 0; attempt < 2; attempt++ {
		var candidate DiagnosticOutput
		if err := r.model.GenerateJSON(ctx, request, &candidate); err != nil {
			return DiagnosticOutput{}, err
		}
		if _, err := validateDiagnosticOutput(ctx, candidate); err != nil {
			return DiagnosticOutput{}, err
		}
		missing, problems := diagnosticCoverageProblems(input, candidate)
		if len(problems) == 0 {
			return candidate, nil
		}
		if attempt == 1 {
			return DiagnosticOutput{}, errors.New("invalid_diagnostic_concept_coverage_after_repair")
		}
		request.Instructions = instructions + " The previous output failed semantic validation. Repair the listed coverage problems, especially every exact name in missing_concept_names. Return a COMPLETE replacement items array, retaining valid existing questions where possible; do not return only the missing additions. Use only exact names from original_input.concept_map.concepts[].name, with no duplicate references within an item."
		request.Input = map[string]any{"original_input": input, "previous_output": candidate, "missing_concept_names": missing, "validation_problems": problems}
	}
	return DiagnosticOutput{}, errors.New("invalid_diagnostic_concept_coverage_after_repair")
}

// This checks the model-facing names before a result can be checkpointed.
// The core still resolves stored concept IDs and grounds every source itself.
func diagnosticCoverageProblems(input DiagnosticInput, output DiagnosticOutput) (missing, problems []string) {
	allowed := map[string]string{}
	counts := map[string]int{}
	for _, concept := range input.Concepts.Concepts {
		allowed[strings.ToLower(concept.Name)] = concept.Name
	}
	if len(output.Items) == 0 || len(output.Items) > input.MaximumItems {
		problems = append(problems, "item count is outside the requested bounds")
	}
	for index, item := range output.Items {
		if len(item.ConceptIDs) == 0 {
			problems = append(problems, fmt.Sprintf("item %d has no concept reference", index+1))
		}
		seen := map[string]bool{}
		for _, reference := range item.ConceptIDs {
			name, ok := allowed[strings.ToLower(reference)]
			if !ok {
				problems = append(problems, fmt.Sprintf("item %d refers to a concept outside the supplied exact names", index+1))
				continue
			}
			if seen[name] {
				problems = append(problems, fmt.Sprintf("item %d repeats a concept reference", index+1))
				continue
			}
			seen[name] = true
			counts[name]++
		}
	}
	for _, concept := range input.Concepts.Concepts {
		if input.MaximumItems != 1 && counts[concept.Name] == 0 {
			missing = append(missing, concept.Name)
		}
		if counts[concept.Name] > domain.MaxItemsPerConcept {
			problems = append(problems, "a supplied concept appears in more than three items")
		}
	}
	if len(missing) > 0 {
		problems = append(problems, "required concepts listed in missing_concept_names were omitted")
	}
	return missing, problems
}

func validateDiagnosticOutput(_ context.Context, output DiagnosticOutput) (DiagnosticOutput, error) {
	if len(output.Items) == 0 || len(output.Items) > domain.MaxDiagnosticItems {
		return output, errors.New("invalid_diagnostic_item_count")
	}
	for _, item := range output.Items {
		if !validDiagnosticAnswer(item) {
			return output, errors.New("invalid_diagnostic_answer_for_item_type")
		}
	}
	return output, nil
}

func collectionSchema[T any](field string, minimum, maximum int) map[string]any {
	schema := model.SchemaFor[T]()
	collection := schema["properties"].(map[string]any)[field].(map[string]any)
	collection["minItems"], collection["maxItems"] = minimum, maximum
	return schema
}

func diagnosticSchema(maximum int, conceptNames ...string) map[string]any {
	schema := collectionSchema[DiagnosticOutput]("items", 1, maximum)
	items := schema["properties"].(map[string]any)["items"].(map[string]any)
	item := items["items"].(map[string]any)
	properties := item["properties"].(map[string]any)
	properties["item_type"].(map[string]any)["enum"] = []string{"single_choice", "multiple_choice", "true_false", "numeric", "short_answer"}
	properties["stem"].(map[string]any)["minLength"] = 1
	conceptIDs := properties["concept_ids"].(map[string]any)
	conceptIDs["minItems"], conceptIDs["uniqueItems"] = 1, true
	if len(conceptNames) > 0 {
		conceptIDs["items"].(map[string]any)["enum"] = conceptNames
		if maximum != 1 {
			coverage := make([]any, 0, len(conceptNames))
			for _, name := range conceptNames {
				coverage = append(coverage, map[string]any{"contains": map[string]any{"type": "object", "required": []string{"concept_ids"}, "properties": map[string]any{"concept_ids": map[string]any{"contains": map[string]any{"const": name}}}}, "minContains": 1, "maxContains": domain.MaxItemsPerConcept})
			}
			items["allOf"] = coverage
		}
	}
	refs := properties["evidence_refs"].(map[string]any)
	refs["minItems"] = 1
	// The core replaces these identifiers with trusted input references. The
	// model need not echo source text, paths or the rest of the input metadata.
	refs["items"].(map[string]any)["required"] = []string{"content_unit_id"}
	item["required"] = []string{"item_type", "stem", "answer", "concept_ids", "evidence_refs", "difficulty", "confidence"}
	for _, field := range []string{"difficulty", "confidence"} {
		properties[field].(map[string]any)["minimum"] = 0
		properties[field].(map[string]any)["maximum"] = 1
	}
	conditions := []any{}
	for _, kind := range []string{"single_choice", "multiple_choice", "true_false", "numeric", "short_answer"} {
		answer := map[string]any{"type": "string", "minLength": 1}
		switch kind {
		case "single_choice":
			answer["pattern"] = "^[A-Z]$"
		case "multiple_choice":
			answer = map[string]any{"type": "array", "minItems": 1, "uniqueItems": true, "items": map[string]any{"type": "string", "pattern": "^[A-Z]$"}}
		case "true_false":
			answer = map[string]any{"type": "boolean"}
		case "numeric":
			answer = map[string]any{"type": "number"}
		}
		then := map[string]any{"properties": map[string]any{"answer": answer}}
		if kind == "single_choice" || kind == "multiple_choice" {
			then["required"] = []string{"options"}
			then["properties"].(map[string]any)["options"] = map[string]any{"type": "array", "minItems": 2, "maxItems": 26, "items": map[string]any{"type": "string"}}
		}
		conditions = append(conditions, map[string]any{"if": map[string]any{"properties": map[string]any{"item_type": map[string]any{"const": kind}}}, "then": then})
	}
	item["allOf"] = conditions
	return schema
}

func validDiagnosticAnswer(item domain.AssessmentItem) bool {
	validOption := func(value string) bool {
		value = strings.ToUpper(strings.TrimSpace(value))
		return len(value) == 1 && value[0] >= 'A' && int(value[0]-'A') < len(item.Options)
	}
	switch item.ItemType {
	case "single_choice":
		answer, ok := item.Answer.(string)
		return ok && len(item.Options) >= 2 && len(item.Options) <= 26 && validOption(answer)
	case "multiple_choice":
		if len(item.Options) < 2 || len(item.Options) > 26 {
			return false
		}
		answers, ok := item.Answer.([]any)
		if !ok {
			if stringsAnswer, stringsOK := item.Answer.([]string); stringsOK {
				for _, answer := range stringsAnswer {
					answers = append(answers, answer)
				}
			}
		}
		seen := map[string]bool{}
		for _, answer := range answers {
			text, textOK := answer.(string)
			text = strings.ToUpper(strings.TrimSpace(text))
			if !textOK || !validOption(text) || seen[text] {
				return false
			}
			seen[text] = true
		}
		return len(answers) > 0
	case "true_false":
		_, ok := item.Answer.(bool)
		return ok
	case "numeric":
		answer, ok := item.Answer.(float64)
		return ok && !math.IsNaN(answer) && !math.IsInf(answer, 0)
	case "short_answer":
		answer, ok := item.Answer.(string)
		return ok && strings.TrimSpace(answer) != ""
	default:
		return false
	}
}

func prepareCourseInput(_ context.Context, input CourseInput) (CourseInput, error) {
	input.Title = strings.TrimSpace(input.Title)
	if input.Title == "" || len(input.Concepts) == 0 || len(input.Route.Selected) == 0 || len(input.Evidence) == 0 {
		return input, errors.New("invalid_course_input")
	}
	return input, nil
}

func (r *Runner) generateCourse(ctx context.Context, input CourseInput) (CourseOutput, error) {
	var output CourseOutput
	err := r.model.GenerateJSON(ctx, model.Request{Task: "personalized_course", Instructions: "Generate grounded pages for every concept, including mastered concepts that may be restored later. Use the exact title, bullets, concept_ids and evidence_unit_ids fields in the schema. Every page must cite evidence unit IDs copied from the input and valid concept IDs or exact supplied concept names. Preserve mixed-concept pages. The application chooses which pages appear in the current route and PPTX.", Schema: collectionSchema[CourseOutput]("pages", 1, 64), Input: input}, &output)
	return output, err
}

func validateCourseOutput(_ context.Context, output CourseOutput) (CourseOutput, error) {
	if len(output.Pages) == 0 {
		return output, errors.New("empty_course")
	}
	for _, page := range output.Pages {
		if len(page.EvidenceUnitIDs) == 0 {
			return output, errors.New("course_page_without_evidence")
		}
	}
	return output, nil
}
