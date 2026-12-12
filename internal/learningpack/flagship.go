package learningpack

import "fmt"

// Flagship is project-authored reference content. Automated fixture verification
// is not a claim of human pedagogical review or measured learning effectiveness.
func Flagship() Package {
	p := Package{SchemaVersion: 1, ID: "sql-foundations", Version: "1.0.1", Title: "SQL 查询与常见误区", Description: "六项技能，30 道分阶段任务。先诊断，再练习，用陌生数据复测；不需要 API Key。参考内容经过自动回归检查，教学质量仍待人工审核与真实用户验证。", License: "CC-BY-4.0", Attribution: "Original lessons, tasks and synthetic data © 2026 Course Generator contributors. Reference links point to SQLite documentation; no upstream prose is redistributed.", Sources: []Source{{ID: "sqlite_select", Title: "SQLite SELECT", URL: "https://www.sqlite.org/lang_select.html", Locator: "SELECT processing, joins, grouping, ordering", License: "Reference link only; original project explanations CC-BY-4.0", Revision: "SQLite SELECT semantics; checked against bundled runtime"}, {ID: "sqlite_expr", Title: "SQLite expressions", URL: "https://www.sqlite.org/lang_expr.html", Locator: "NULL and comparison expressions", License: "Reference link only; original project explanations CC-BY-4.0", Revision: "SQLite expression semantics; checked against bundled runtime"}}}
	titles := []string{"过滤记录", "处理 NULL", "连接表", "聚合结果", "筛选分组", "排序与并列"}
	ids := []string{"filter", "nulls", "joins", "aggregate", "having", "ordering"}
	lessons := []string{
		"# 过滤记录\nSELECT 决定返回哪些列，WHERE 决定保留哪些记录。AND 要求两个条件同时成立。先确定每一行代表什么，再写条件。\n\n例：SELECT name FROM people WHERE score >= 80 AND team_id = 1;\n\n边界：>= 包含边界值，> 不包含。没有 ORDER BY 时不要依赖显示顺序。",
		"# 处理 NULL\nNULL 表示缺失信息，不是零或空字符串。用 IS NULL / IS NOT NULL 检查缺失，不能用 = NULL。\n\n例：SELECT name FROM people WHERE score IS NULL;\n\nCOUNT(*) 数行，COUNT(score) 只数非 NULL 的 score。",
		"# 连接表\nJOIN 的 ON 条件描述两张表的关联。INNER JOIN 只保留能匹配的行。LEFT JOIN 保留左表所有行，没有匹配的右侧列为 NULL。\n\n例：SELECT p.name, t.label FROM people p LEFT JOIN teams t ON p.team_id = t.id;\n\n右表条件写进 WHERE 可能丢掉 LEFT JOIN 产生的 NULL 行。检查重复键是否会扩张结果。",
		"# 聚合结果\nGROUP BY 将记录分组；COUNT(*) 计算每组行数，COUNT(score) 忽略缺失分数。SUM 和 AVG 同样忽略 NULL。\n\n例：SELECT team_id, COUNT(*) FROM people GROUP BY team_id;\n\n不要返回既未分组又未聚合的列：它通常不能表达稳定的业务含义。",
		"# 筛选分组\nWHERE 在聚合之前筛选记录，HAVING 在聚合之后筛选分组。先想清楚条件约束单条记录还是整组统计。\n\n例：SELECT team_id, COUNT(*) FROM people GROUP BY team_id HAVING COUNT(*) >= 2;\n\nCOUNT(score) 和 COUNT(*) 在存在缺失分数时不同。",
		"# 排序与并列\nORDER BY 指定结果顺序。分数相同时用唯一 id 作第二排序条件，才能得到稳定的前 N 名。\n\n例：SELECT name FROM people WHERE score IS NOT NULL ORDER BY score DESC, id ASC LIMIT 3;\n\nLIMIT 没有 ORDER BY 时不代表最高、最低或最早。",
	}
	for i, id := range ids {
		prereqs := []string{}
		if i > 0 {
			prereqs = []string{"filter"}
		}
		if id == "having" {
			prereqs = []string{"aggregate"}
		}
		p.Skills = append(p.Skills, Skill{ID: id, Title: titles[i], Lesson: lessons[i], SourceIDs: []string{"sqlite_select", "sqlite_expr"}, Prerequisites: prereqs})
	}
	// Each column is a distinct stage, with distinct tasks and fixture values.
	prompts := [][]string{
		{"返回 score >= 70 的人的 name。", "返回 team_id = 1 且 score < 80 的人的 name。", "返回 score >= 60 且 score < 90 的人的 name。", "返回 team_id = 2 且 score >= 50 的人的 name。", "返回 score < 60 或 team_id = 3 的人的 name。"},
		{"返回缺失 score 的人的 name。", "返回有 score 的人的 name。", "返回缺失 team_id 的人的 name。", "返回缺失 score 且 team_id = 2 的人的 name。", "返回既有 score 又缺失 team_id 的人的 name。"},
		{"用内连接返回能匹配团队的人的 name 和团队 label。", "用左连接返回所有人的 name 和团队 label。", "返回没有匹配团队的人的 name。", "返回团队 label 为 Blue 的人的 name。", "返回团队 label 为 Green 的人的 name 和 score。"},
		{"返回人数 COUNT(*)，只返回一个数。", "返回非空 score 数量，只返回一个数。", "按 team_id 返回 team_id、人数。", "按 team_id 返回 team_id、非空 score 数量。", "按 team_id 返回 team_id、score 总和。"},
		{"按 team_id 返回 team_id、人数，只保留人数 >= 2 的组。", "按 team_id 返回 team_id、非空 score 数量，只保留非空 score 数量 >= 2 的组。", "按 team_id 返回 team_id、score 总和，只保留总和 >= 100 的组。", "按 team_id 返回 team_id、平均 score，只保留平均 score >= 60 的组。", "先保留 score >= 50 的人，再按 team_id 返回 team_id、人数，只保留人数 >= 2 的组。"},
		{"返回有 score 的人的 name，按 score 降序、id 升序。", "返回人的 name，按 id 降序，只取前 2 行。", "返回有 score 的人的 name，按 score 升序、id 升序，只取前 3 行。", "返回有 score 的人的 name，按 score 降序、id 降序，只取前 3 行。", "返回 team_id = 2 的人的 name，按 id 升序。"},
	}
	solutions := [][]string{
		{"SELECT name FROM people WHERE score >= 70", "SELECT name FROM people WHERE team_id=1 AND score<80", "SELECT name FROM people WHERE score>=60 AND score<90", "SELECT name FROM people WHERE team_id=2 AND score>=50", "SELECT name FROM people WHERE score<60 OR team_id=3"},
		{"SELECT name FROM people WHERE score IS NULL", "SELECT name FROM people WHERE score IS NOT NULL", "SELECT name FROM people WHERE team_id IS NULL", "SELECT name FROM people WHERE score IS NULL AND team_id=2", "SELECT name FROM people WHERE score IS NOT NULL AND team_id IS NULL"},
		{"SELECT p.name,t.label FROM people p JOIN teams t ON p.team_id=t.id", "SELECT p.name,t.label FROM people p LEFT JOIN teams t ON p.team_id=t.id", "SELECT p.name FROM people p LEFT JOIN teams t ON p.team_id=t.id WHERE t.id IS NULL", "SELECT p.name FROM people p JOIN teams t ON p.team_id=t.id WHERE t.label='Blue'", "SELECT p.name,p.score FROM people p JOIN teams t ON p.team_id=t.id WHERE t.label='Green'"},
		{"SELECT COUNT(*) FROM people", "SELECT COUNT(score) FROM people", "SELECT team_id,COUNT(*) FROM people GROUP BY team_id", "SELECT team_id,COUNT(score) FROM people GROUP BY team_id", "SELECT team_id,SUM(score) FROM people GROUP BY team_id"},
		{"SELECT team_id,COUNT(*) FROM people GROUP BY team_id HAVING COUNT(*)>=2", "SELECT team_id,COUNT(score) FROM people GROUP BY team_id HAVING COUNT(score)>=2", "SELECT team_id,SUM(score) FROM people GROUP BY team_id HAVING SUM(score)>=100", "SELECT team_id,AVG(score) FROM people GROUP BY team_id HAVING AVG(score)>=60", "SELECT team_id,COUNT(*) FROM people WHERE score>=50 GROUP BY team_id HAVING COUNT(*)>=2"},
		{"SELECT name FROM people WHERE score IS NOT NULL ORDER BY score DESC,id ASC", "SELECT name FROM people ORDER BY id DESC LIMIT 2", "SELECT name FROM people WHERE score IS NOT NULL ORDER BY score ASC,id ASC LIMIT 3", "SELECT name FROM people WHERE score IS NOT NULL ORDER BY score DESC,id DESC LIMIT 3", "SELECT name FROM people WHERE team_id=2 ORDER BY id ASC"},
	}
	phases := []string{"pretest", "pretest", "practice", "posttest", "review_7d"}
	for i, id := range ids {
		for j, phase := range phases {
			p.Questions = append(p.Questions, Question{ID: fmt.Sprintf("%s_%d", id, j+1), SkillID: id, Phase: phase, Prompt: prompts[i][j], Hint: "先检查本技能讲解，再确认返回列、NULL 与边界条件。使用提示的通过会单独记录。", Solution: solutions[i][j], Ordered: id == "ordering", Fixtures: []Fixture{fixture(j * 2), fixture(j*2 + 1)}})
		}
	}
	p.ContentHash = p.Hash()
	return p
}

func fixture(seed int) Fixture {
	if seed%2 == 0 {
		return exampleFixture(seed)
	}
	// The second dataset is deliberately unlike the worked example. IDs do
	// not follow insertion order, both ends of the score range have ties,
	// and a team's label cannot be inferred from its example ID.
	stage := seed / 2
	person := func(id int, name string, team, score any) []any {
		return []any{id + 30*stage, fmt.Sprintf("%s_%d", name, seed), team, score}
	}
	rows := [][]any{
		person(19, "Lea", 3, 90),
		person(18, "Kim", 1, 80),
		person(14, "Jo", 2, 50),
		person(23, "Dee", 1, 20),
		person(2, "Xia", 2, 90),
		person(11, "Ray", 2, 49-stage),
		person(7, "Zoe", 2, nil),
		person(6, "Alex", 3, 30),
		person(12, "Kai", 3, nil),
		person(4, "Mel", nil, nil),
		person(21, "Zen", nil, 20),
		person(25, "Nik", 0, 0),
		person(27, "Tay", 0, 60),
		person(29, "Sam", 1, nil),
		person(15, "Vic", 9, nil),
	}
	// Team 1 sums to exactly 100, team 3 averages exactly 60, team 2
	// has exactly two scores >= 50, and team 9 has only missing scores.
	teams := [][]any{{0, "Gold"}, {1, "Green"}, {2, "Red"}, {3, "Blue"}, {4, "Empty"}}
	return peopleFixture(rows, teams)
}

func exampleFixture(seed int) Fixture {
	n := func(s string) string { return fmt.Sprintf("%s_%d", s, seed) }
	rows := [][]any{{1, n("Ada"), 1, 70}, {2, n("Bo"), 1, 90}, {3, n("Cy"), 2, nil}, {4, n("Dee"), 2, 55}, {5, n("Eve"), 3, 85}, {6, n("Fox"), nil, 40}, {7, n("Gia"), 9, 90}, {8, n("Hal"), 2, 70}, {9, n("Ada"), 1, 70}}
	return peopleFixture(rows, [][]any{{1, "Red"}, {2, "Blue"}, {3, "Green"}, {4, "Empty"}})
}

func peopleFixture(rows, teams [][]any) Fixture {
	return Fixture{Tables: []Table{
		{Name: "people", Columns: []Column{{"id", "INTEGER"}, {"name", "TEXT"}, {"team_id", "INTEGER"}, {"score", "INTEGER"}}, Rows: rows},
		{Name: "teams", Columns: []Column{{"id", "INTEGER"}, {"label", "TEXT"}}, Rows: teams},
	}}
}
