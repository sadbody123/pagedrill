package learningpack

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

type Grade struct {
	Correct       bool   `json:"correct"`
	Status        string `json:"status"`
	Feedback      string `json:"feedback"`
	GraderVersion string `json:"grader_version"`
}
type WorkerRequest struct {
	Question Question `json:"question"`
	SQL      string   `json:"sql"`
}
type Grader func(context.Context, Question, string) (Grade, error)

var workers = make(chan struct{}, 2)

// ProcessGrader is used by production. Workers receive only synthetic fixture
// data and the submitted query; never the app database path or credentials.
func ProcessGrader(ctx context.Context, q Question, answer string) (Grade, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	select {
	case workers <- struct{}{}:
		defer func() { <-workers }()
	case <-ctx.Done():
		return Grade{}, ctx.Err()
	}
	exe, err := os.Executable()
	if err != nil {
		return Grade{}, err
	}
	data, err := json.Marshal(WorkerRequest{q, answer})
	if err != nil {
		return Grade{}, err
	}
	cmd := exec.CommandContext(ctx, exe, "sql-worker")
	cmd.Stdin = bytes.NewReader(data)
	cmd.Env = []string{"SYSTEMROOT=" + os.Getenv("SYSTEMROOT"), "GOMEMLIMIT=128MiB"}
	var output bytes.Buffer
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		return Grade{}, fmt.Errorf("SQL worker failed or timed out")
	}
	var result Grade
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		return Grade{}, err
	}
	return result, nil
}

func RunWorker(input io.Reader, output io.Writer) error {
	var request WorkerRequest
	d := json.NewDecoder(io.LimitReader(input, MaxArchiveSize+1))
	d.DisallowUnknownFields()
	if err := d.Decode(&request); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// SQLite's heap limit is process-global: set it only in this disposable worker.
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "PRAGMA hard_heap_limit=67108864")
	db.Close()
	if err != nil {
		return err
	}
	result, err := GradeSQL(ctx, request.Question, request.SQL)
	if err != nil {
		result = Grade{Status: "unverified", Feedback: err.Error(), GraderVersion: GraderVersion}
	}
	return json.NewEncoder(output).Encode(result)
}

func GradeSQL(ctx context.Context, q Question, answer string) (Grade, error) {
	result := Grade{Status: "verified", GraderVersion: GraderVersion}
	if len(q.Fixtures) < 2 || len(q.Fixtures) > 8 {
		return result, fmt.Errorf("at least two scoring fixtures required")
	}
	for _, f := range q.Fixtures {
		if err := validateFixture(f); err != nil {
			return result, err
		}
		expected, err := query(ctx, f, q.Solution, q.Ordered)
		if err != nil {
			return result, fmt.Errorf("invalid reference query: %w", err)
		}
		actual, err := query(ctx, f, answer, q.Ordered)
		if err != nil {
			if ctx.Err() != nil {
				return Grade{}, ctx.Err()
			}
			if strings.Contains(err.Error(), "out of memory") || strings.Contains(err.Error(), "结果超过限制") {
				return Grade{}, fmt.Errorf("grading resource limit: %w", err)
			}
			result.Feedback = "查询未通过：" + err.Error()
			return result, nil
		}
		if !equalRows(expected, actual) {
			result.Feedback = "结果与任务要求不一致。检查返回列、重复行、NULL、边界和排序；未通过全部评分数据。"
			return result, nil
		}
	}
	result.Correct = true
	result.Feedback = "已通过本题全部评分数据。这只记录本次任务结果，不代表已掌握整个技能。"
	return result, nil
}

func query(ctx context.Context, fixture Fixture, statement string, ordered bool) ([]string, error) {
	statement = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(statement), ";"))
	// Deliberately narrow v1: no comments or extra statements. The authorizer
	// below is the actual operation boundary, not a keyword blacklist.
	if statement == "" || len(statement) > 8192 || strings.ContainsAny(statement, ";\x00") || strings.Contains(statement, "--") || strings.Contains(statement, "/*") {
		return nil, fmt.Errorf("需要一条不含注释的只读查询，最多 8192 字节")
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	for _, pragma := range []string{"PRAGMA temp_store=MEMORY", "PRAGMA trusted_schema=OFF"} {
		if _, err = conn.ExecContext(ctx, pragma); err != nil {
			return nil, err
		}
	}
	tables := map[string]bool{}
	for _, t := range fixture.Tables {
		tables[t.Name] = true
		cols := []string{}
		placeholders := []string{}
		for _, c := range t.Columns {
			cols = append(cols, `"`+c.Name+`" `+c.Type)
			placeholders = append(placeholders, "?")
		}
		if _, err = conn.ExecContext(ctx, `CREATE TABLE "`+t.Name+`" (`+strings.Join(cols, ",")+")"); err != nil {
			return nil, err
		}
		for _, row := range t.Rows {
			if _, err = conn.ExecContext(ctx, `INSERT INTO "`+t.Name+`" VALUES (`+strings.Join(placeholders, ",")+")", row...); err != nil {
				return nil, err
			}
		}
	}
	for id, value := range map[int]int{sqlite3.SQLITE_LIMIT_ATTACHED: 0, sqlite3.SQLITE_LIMIT_LENGTH: 65536, sqlite3.SQLITE_LIMIT_SQL_LENGTH: 8192, sqlite3.SQLITE_LIMIT_COLUMN: 64, sqlite3.SQLITE_LIMIT_EXPR_DEPTH: 32, sqlite3.SQLITE_LIMIT_COMPOUND_SELECT: 8, sqlite3.SQLITE_LIMIT_VDBE_OP: 25000} {
		if _, err = sqlite.Limit(conn, id, value); err != nil {
			return nil, err
		}
	}
	if _, err = conn.ExecContext(ctx, "PRAGMA query_only=ON"); err != nil {
		return nil, err
	}
	err = conn.Raw(func(raw any) error {
		a, ok := raw.(sqlite.AuthorizerRegisterer)
		if !ok {
			return fmt.Errorf("SQLite authorizer unavailable")
		}
		return a.RegisterAuthorizer(func(action sqlite.AuthorizerActionCode, arg1, arg2, database, view string) sqlite.AuthorizerReturnCode {
			switch action {
			case sqlite.AuthSelect:
				return sqlite.AuthorizerOK
			case sqlite.AuthRead:
				// SQLite reports an empty column and database for COUNT(*)'s
				// table-only read. Only explicitly supplied fixture tables qualify.
				if (database == "main" || (database == "" && arg2 == "")) && tables[arg1] {
					return sqlite.AuthorizerOK
				}
			case sqlite.AuthFunction:
				switch strings.ToLower(arg2) {
				case "count", "sum", "avg", "min", "max", "coalesce", "ifnull", "nullif", "abs", "round", "length", "lower", "upper":
					return sqlite.AuthorizerOK
				}
			}
			return sqlite.AuthorizerDeny
		})
	})
	if err != nil {
		return nil, err
	}
	rows, err := conn.QueryContext(ctx, statement)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	result := []string{fmt.Sprintf("columns:%d", len(columns))}
	total := 0
	for rows.Next() {
		values := make([]any, len(columns))
		dest := make([]any, len(columns))
		for i := range values {
			dest[i] = &values[i]
		}
		if err = rows.Scan(dest...); err != nil {
			return nil, err
		}
		b, err := json.Marshal(values)
		if err != nil {
			return nil, err
		}
		total += len(b)
		if len(result) > 2000 || total > 262144 {
			return nil, fmt.Errorf("结果超过限制")
		}
		result = append(result, string(b))
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if !ordered {
		sort.Strings(result[1:])
	}
	return result, nil
}
func equalRows(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
