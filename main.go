package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

// 상태파일 구조
type State struct {
	Last string `json:"last"`
}

// state.json에서 마지막 워터마크 읽기
func loadState(path string) (time.Time, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		// 파일 없으면 1970년으로 시작
		return time.Unix(0, 0).UTC(), nil
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return time.Unix(0, 0).UTC(), nil
	}
	t, err := time.Parse(time.RFC3339, s.Last)
	if err != nil {
		return time.Unix(0, 0).UTC(), nil
	}
	return t, nil
}

// state.json에 마지막 워터마크 저장
func saveState(path string, t time.Time) error {
	b, _ := json.Marshal(State{Last: t.UTC().Format(time.RFC3339)})
	return os.WriteFile(path, b, 0644)
}

func main() {
	// 환경변수에서 설정 읽기
	dsn := os.Getenv("MYSQL_DSN") // 예: root:pass@tcp(mysql:3306)/appdb?parseTime=true&loc=UTC
	table := os.Getenv("TABLE")   // 예: users
	wmCol := os.Getenv("WM_COL")  // 예: updated_at
	out := os.Getenv("OUT")       // 예: /data/out.ndjson

	if dsn == "" || table == "" || wmCol == "" || out == "" {
		fmt.Println("환경변수 MYSQL_DSN, TABLE, WM_COL, OUT을 설정하세요.")
		os.Exit(1)
	}

	// 마지막 워터마크 읽기
	last, _ := loadState("/data/state.json")

	// MySQL 연결
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		panic(err)
	}
	defer db.Close()

	// 쿼리: 워터마크 이후의 데이터만
	q := fmt.Sprintf("SELECT * FROM %s WHERE %s > ? ORDER BY %s ASC", table, wmCol, wmCol)

	ctx := context.Background()
	rows, err := db.QueryContext(ctx, q, last)
	if err != nil {
		panic(err)
	}
	defer rows.Close()

	cols, _ := rows.Columns()

	// 결과 저장 파일
	outf, err := os.Create(out)
	if err != nil {
		panic(err)
	}
	defer outf.Close()

	maxTS := last // 이번 실행에서 가장 최근 updated_at

	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}

		if err := rows.Scan(ptrs...); err != nil {
			panic(err)
		}

		rec := map[string]any{}

		for i, c := range cols {
			v := *(ptrs[i].(*any))

			// 워터마크 컬럼이면 가장 최신 시간 추적
			if c == wmCol {
				switch t := v.(type) {
				case time.Time:
					if t.After(maxTS) {
						maxTS = t
					}
				case []byte:
					if ts, err := time.Parse("2006-01-02 15:04:05", string(t)); err == nil && ts.After(maxTS) {
						maxTS = ts
					}
				case string:
					if ts, err := time.Parse(time.RFC3339, t); err == nil && ts.After(maxTS) {
						maxTS = ts
					}
				}
			}

			// JSON 직렬화용 타입 변환
			switch t := v.(type) {
			case []byte:
				rec[c] = string(t) 
			case time.Time:
				rec[c] = t.UTC().Format(time.RFC3339) 
			default:
				rec[c] = t
			}
		}

		b, _ := json.Marshal(rec)
		outf.Write(b)
		outf.WriteString("\n")
	}

	if err := rows.Err(); err != nil {
		panic(err)
	}

	// 다음 실행을 위해 state.json 갱신
	if maxTS.After(last) {
		if err := saveState("/data/state.json", maxTS); err != nil {
			panic(err)
		}
	}

	fmt.Println("DONE. ndjson:", out, "last:", maxTS.UTC().Format(time.RFC3339))
}
