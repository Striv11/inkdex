// Command inkdex indexes a directory of text files and searches it.
//
//	inkdex search [-k N] [-snippets=false] <dir> <query...>
//	inkdex serve [-addr host:port] <dir>
//	inkdex bench [-docs N] [-queries N] [-seed N]
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Striv11/inkdex/internal/bench"
	"github.com/Striv11/inkdex/internal/index"
	"github.com/Striv11/inkdex/internal/query"
	"github.com/Striv11/inkdex/internal/server"
	"github.com/Striv11/inkdex/internal/snippet"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "inkdex:", err)
		os.Exit(1)
	}
}

const usage = "usage: inkdex search [-k N] [-snippets=false] <dir> <query...>\n       inkdex serve [-addr host:port] <dir>\n       inkdex bench [-docs N] [-queries N] [-seed N]"

func run(args []string, out *os.File) error {
	if len(args) > 0 && args[0] == "serve" {
		return serve(args[1:], out)
	}
	if len(args) > 0 && args[0] == "bench" {
		return benchCmd(args[1:], out)
	}
	if len(args) == 0 || args[0] != "search" {
		return fmt.Errorf(usage)
	}
	fl := flag.NewFlagSet("search", flag.ContinueOnError)
	k := fl.Int("k", 10, "number of results")
	snippets := fl.Bool("snippets", true, "show a highlighted excerpt under each hit")
	if err := fl.Parse(args[1:]); err != nil {
		return err
	}
	if fl.NArg() < 2 {
		return fmt.Errorf(usage)
	}
	ix, texts, err := buildIndex(fl.Arg(0))
	if err != nil {
		return err
	}
	qs := strings.Join(fl.Args()[1:], " ")
	q, err := query.Parse(qs)
	if err != nil { // unterminated quote: fall back to plain terms, like Index.Search
		q, _ = query.Parse(strings.ReplaceAll(qs, `"`, " "))
	}
	hits := ix.SearchQuery(q, *k)
	fmt.Fprintf(out, "%d docs indexed, %d hits\n", ix.NumDocs(), len(hits))
	for i, h := range hits {
		fmt.Fprintf(out, "%2d. %-40s %.3f\n", i+1, h.Name, h.Score)
		if *snippets {
			if sn := snippet.Make(texts[h.Name], q, snippet.Options{}); sn != "" {
				fmt.Fprintf(out, "      %s\n", sn)
			}
		}
	}
	return nil
}

// serve indexes dir and serves the web UI and JSON API until the process ends.
func serve(args []string, out *os.File) error {
	fl := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fl.String("addr", "127.0.0.1:8080", "listen address")
	if err := fl.Parse(args); err != nil {
		return err
	}
	if fl.NArg() != 1 {
		return fmt.Errorf(usage)
	}
	ix, texts, err := buildIndex(fl.Arg(0))
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%d docs indexed; listening on http://%s\n", ix.NumDocs(), *addr)
	srv := &http.Server{Addr: *addr, Handler: server.Handler(ix, texts), ReadHeaderTimeout: 5 * time.Second}
	return srv.ListenAndServe()
}

// buildIndex indexes every .txt/.md file under dir and also returns the texts
// by name, which snippets are cut from.
func buildIndex(dir string) (*index.Index, map[string]string, error) {
	ix := index.New()
	texts := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".txt", ".md":
		default:
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		ix.Add(rel, string(data))
		texts[rel] = string(data)
		return nil
	})
	return ix, texts, err
}

// benchCmd runs the synthetic benchmark and prints indexing throughput and
// query latency percentiles.
func benchCmd(args []string, out *os.File) error {
	fl := flag.NewFlagSet("bench", flag.ContinueOnError)
	c := bench.Config{}
	fl.IntVar(&c.Docs, "docs", 100000, "documents to generate")
	fl.IntVar(&c.Queries, "queries", 2000, "timed queries")
	fl.Int64Var(&c.Seed, "seed", 1, "generator seed")
	if err := fl.Parse(args); err != nil {
		return err
	}
	if c.Docs < 1 || c.Queries < 1 {
		return fmt.Errorf("-docs and -queries must be positive")
	}
	fmt.Fprintln(out, bench.Run(c))
	return nil
}
