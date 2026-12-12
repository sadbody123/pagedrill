package appcore

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sadbody123/pagedrill/internal/learningpack"
)

func (c *Core) Packages() *learningpack.Service {
	return learningpack.NewService(c.Database(), learningpack.ProcessGrader)
}

// CoursePackage exports generated content as an explicitly unverified draft.
// Original documents and learner answers are not included.
func (c *Core) CoursePackage(ctx context.Context, id string) (learningpack.Package, error) {
	course, err := c.GetCourse(ctx, id)
	if err != nil {
		return learningpack.Package{}, err
	}
	p := learningpack.Package{SchemaVersion: 1, ID: "course-" + id, Version: fmt.Sprintf("%d", course.PlanRevision), Title: course.Title, Description: "从个人资料生成的待验证学习包。自检题不提供可靠自动评分；分享前请确认资料的使用与再分发权限。", License: "private-no-redistribution", Attribution: "User-provided material; upstream rights retained. Generated explanations and self-check prompts require review."}
	seen := map[string]bool{}
	for i, page := range course.Pages {
		skillID := fmt.Sprintf("unit_%d", i+1)
		sourceIDs := []string{}
		for j, ref := range page.Evidence {
			sourceID := fmt.Sprintf("source_%d_%d", i+1, j+1)
			if !seen[sourceID] {
				// Export only portable location coordinates, never asset paths or
				// arbitrary parser metadata tied to the originating machine.
				location := map[string]any{}
				for _, key := range []string{"page", "slide", "paragraph", "line", "line_start", "line_end"} {
					if v, ok := ref.Locator[key]; ok {
						switch v.(type) {
						case int, int64, float64:
							location[key] = v
						}
					}
				}
				locator, _ := json.Marshal(location)
				p.Sources = append(p.Sources, learningpack.Source{ID: sourceID, Title: ref.DocumentTitle, URL: "urn:course-generator:document:" + ref.DocumentID, Locator: string(locator), Revision: ref.ExcerptHash, License: "private-no-redistribution"})
				seen[sourceID] = true
			}
			sourceIDs = append(sourceIDs, sourceID)
		}
		if len(sourceIDs) == 0 {
			continue
		}
		lesson := "# " + page.Title + "\n"
		for _, bullet := range page.Bullets {
			lesson += "\n- " + bullet
		}
		p.Skills = append(p.Skills, learningpack.Skill{ID: skillID, Title: page.Title, Lesson: lesson, SourceIDs: sourceIDs, Prerequisites: []string{}})
		for _, phase := range []string{"pretest", "practice", "posttest", "review_7d"} {
			prompt := map[string]string{"pretest": "在阅读前，写下你对本主题的解释和不确定之处。", "practice": "结合材料写出一个例子，并指出解释的依据。", "posttest": "换一个未使用过的情境应用本主题，并说明边界条件。", "review_7d": "不看笔记回忆本主题，并写出一个新例子。"}[phase]
			p.Questions = append(p.Questions, learningpack.Question{Kind: "self_check", ID: skillID + "_" + phase, SkillID: skillID, Phase: phase, Prompt: page.Title + "：" + prompt, Hint: "对照本单元来源检查自己的解释；这是自检，不是经过验证的能力测量。"})
		}
	}
	p.ContentHash = p.Hash()
	return p, p.Validate()
}
