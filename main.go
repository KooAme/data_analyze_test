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

type State struct {
	Last string `json:"last"`
}

func loadState(path string) (time.Time, error) {
	b, err := os.ReadFile(path)
	if err != nil {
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

func saveState(path string, t time.Time) error {
	b, _ := json.Marshal(State{Last: t.UTC().Format(time.RFC3339)})
	return os.WriteFile(path, b, 0644)
}

func main() {
	dsn := os.Getenv("MYSQL_DSN")
	table := os.Getenv("TABLE")
	wmCol := os.Getenv("WM_COL")
	out := os.Getenv("OUT")
	if dsn == "" || table == "" || wmCol == "" || out == "" {
		fmt.Println("set env: MYSQL_DSN, TABLE, WM_COL, OUT")
		os.Exit(1)
	}

	last, _ := loadState("/data/state.json")

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		panic(err)
	}
	defer db.Close()

	q := fmt.Sprintf("SELECT * FROM %s WHERE %s > ? ORDER BY %s ASC", table, wmCol, wmCol)

	ctx := context.Background()
	rows, err := db.QueryContext(ctx, q, last)
	if err != nil {
		panic(err)
	}
	defer rows.Close()

	cols, _ := rows.Columns()
	outf, err := os.Create(out)
	if err != nil {
		panic(err)
	}
	defer outf.Close()

	maxTS := last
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
			rec[c] = *(ptrs[i].(*any))
		}

		if raw, ok := rec[wmCol]; ok {
			switch v := raw.(type) {
			case time.Time:
				if v.After(maxTS) {
					maxTS = v
				}
			case []byte:
				if t, err := time.Parse("2006-01-02 15:04:05", string(v)); err == nil {
					if t.After(maxTS) {
						maxTS = t
					}
				}
			}
		}

		b, _ := json.Marshal(rec)
		outf.Write(b)
		outf.WriteString("\n")
	}
	if err := rows.Err(); err != nil {
		panic(err)
	}

	if maxTS.After(last) {
		if err := saveState("/data/state.json", maxTS); err != nil {
			panic(err)
		}
	}

	fmt.Println("DONE. ndjson:", out, "last:", maxTS.UTC().Format(time.RFC3339))
}
