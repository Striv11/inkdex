// Command inkdex indexes a directory of text files and searches it.
//
//	inkdex search [-k N] <dir> <query...>
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Striv11/inkdex/internal/index"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "inkdex:", err)
		os.Exit(1)
	}
}

func run(args []string, out *os.File) error {
	if len(args) == 0 || args[0] != "search" {
		return fmt.Errorf("usage: inkdex search [-k N] <dir> <query...>")
	}
	fl := flag.NewFlagSet("search", flag.ContinueOnError)
	k := fl.Int("k", 10, "number of results")
	if err := fl.Parse(args[1:]); err != nil {
		return err
	}
	if fl.NArg() < 2 {
		return fmt.Errorf("usage: inkdex search [-k N] <dir> <query...>")
	}
	ix, err := buildIndex(fl.Arg(0))
	if err != nil {
		return err
	}
	hits := ix.Search(strings.Join(fl.Args()[1:], " "), *k)
	fmt.Fprintf(out, "%d docs indexed, %d hits\n", ix.NumDocs(), len(hits))
	for i, h := range hits {
		fmt.Fprintf(out, "%2d. %-40s %.3f\n", i+1, h.Name, h.Score)
	}
	return nil
}

func buildIndex(dir string) (*index.Index, error) {
	ix := index.New()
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
		return nil
	})
	return ix, err
}
