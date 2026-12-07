package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"iter"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/sandlayth/uvsh/internal/browse"
	"github.com/sandlayth/uvsh/internal/catalog"
	"github.com/sandlayth/uvsh/internal/catalog/backend"
	"github.com/sandlayth/uvsh/internal/digest"
	"github.com/sandlayth/uvsh/internal/uvsh"
)

func runLs(ctx context.Context, args []string, stdout, stderr io.Writer) (err error) {
	fs := flag.NewFlagSet("ls", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dsn := fs.String("db", "", "catalog `dsn`, as <backend>:<location> (required; backends: "+strings.Join(backend.Supported(), ", ")+")")
	page := fs.Int("page", 1000, "entries fetched per catalog query")
	after := fs.String("after", "", "start after the entries named `name`")
	limit := fs.Int("limit", 0, "stop after `n` entries (0: no limit)")
	recursive := fs.Bool("R", false, "list everything below path, depth first, as scan walk prints it")
	dups := fs.Bool("dups", false, "add each file's duplicates in its own root and in the others")
	algo := fs.String("algo", digest.Default, "with -dups, whose hashes to compare: "+strings.Join(digest.Algorithms(), ", "))
	sameName := fs.Bool("enforce-name-matching", false, "with -dups, duplicates must have the same name too")
	maxDups := fs.Int("max-dups", -1, "only list files with at most `n` known duplicates (implies -dups)")
	maxExternal := fs.Int("max-external-dups", -1, "only list files with at most `n` known duplicates in other roots (implies -dups)")
	missing := fs.Bool("missing", false, "list the files at or below path that went missing and whose content may be lost")
	since := fs.Int64("since", 0, "with -missing, only what the scans from this `id` on found missing")
	all := fs.Bool("all", false, "with -missing, also the files whose content was moved or copied")
	ids := fs.Bool("ids", false, "in a tree, add each node's id: what tells apart files of the same name")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: uvsh ls -db dsn [-page n] [-after name] [-limit n] [dup flags] [path]")
		fmt.Fprintln(stderr, "       uvsh ls -db dsn -R [-page n] [dup flags] path")
		fmt.Fprintln(stderr, "       uvsh ls -db dsn -missing [-since id] [-all] [-algo name] [-page n] path")
		fmt.Fprintln(stderr, "       uvsh ls -db dsn [-R] [-ids] [-page n] [-after name] [-limit n] tree:/path")
		fmt.Fprintln(stderr, "\ndup flags: -dups [-algo name] [-enforce-name-matching] [-max-dups n] [-max-external-dups n]")
		fmt.Fprintln(stderr, "\nList a directory from the catalog, without touching the disk. Without a path,")
		fmt.Fprintln(stderr, "list the registered roots, then the trees. In a tree, each line adds the file's")
		fmt.Fprintln(stderr, "disk path and whether it is present or missing, \"-\" for a folder; a name")
		fmt.Fprintln(stderr, "that is both a folder's and files' lists the folder.")
		fmt.Fprintln(stderr, "\nflags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return errUsage
	}
	filtered := *maxDups >= 0 || *maxExternal >= 0
	*dups = *dups || filtered
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	pageOpts := *after != "" || *limit != 0
	treeName, inTree, treeOK := "", "", false
	if fs.NArg() == 1 {
		treeName, inTree, treeOK = treePath(fs.Arg(0))
	}
	if *dsn == "" || fs.NArg() > 1 || (treeOK && (*dups || *missing || set["algo"])) || (*ids && !treeOK) || *page < 1 || *limit < 0 || (fs.NArg() == 0 && (pageOpts || *recursive || *dups || *missing)) ||
		(*recursive && pageOpts) || (set["algo"] && !*dups && !*missing) || (set["enforce-name-matching"] && !*dups) ||
		(*missing && (*dups || *recursive || pageOpts)) || ((set["since"] || set["all"]) && !*missing) || *since < 0 ||
		!slices.Contains(digest.Algorithms(), *algo) ||
		*maxDups < -1 || *maxExternal < -1 {
		fs.Usage()
		return errUsage
	}

	cat, err := backend.Open(ctx, *dsn)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, cat.Close()) }()

	if fs.NArg() == 0 {
		roots, err := cat.Roots(ctx)
		if err != nil {
			return err
		}
		for _, r := range roots {
			fmt.Fprintf(stdout, "root\t-\t%s\t%s\n", r.Added.UTC().Format(time.RFC3339), quoteIfNeeded(r.Path))
		}
		trees, err := cat.Trees(ctx)
		if err != nil {
			return err
		}
		for _, t := range trees {
			fmt.Fprintf(stdout, "tree\t-\t%s\t%s\n", t.Created.UTC().Format(time.RFC3339), quoteIfNeeded(t.Name+":"))
		}
		return nil
	}

	if treeOK {
		return lsTree(ctx, cat, treeName, inTree, *recursive, *ids, *after, *limit, *page, stdout)
	}
	// No EvalSymlinks: the path is looked up in the catalog, never on disk.
	dir, err := filepath.Abs(fs.Arg(0))
	if err != nil {
		return err
	}
	spec := catalog.DuplicateSpec{Algo: *algo, SameName: *sameName}
	if *missing {
		// Paths are relative to dir, as -R prints them.
		for m, err := range browse.MissingBelow(ctx, cat, dir, *since, spec, *page) {
			if err != nil {
				return err
			}
			if !*all && (m.Status == catalog.Moved || m.Status == catalog.Copied) {
				continue // the content is safe
			}
			rel := filepath.Base(m.Path)
			if m.Path != dir {
				if rel, err = filepath.Rel(dir, m.Path); err != nil {
					return err
				}
			}
			level, where := missingColumns(m)
			printEntry(stdout, uvsh.Entry{Path: filepath.ToSlash(rel), Kind: uvsh.File, Size: m.Size, ModTime: m.ModTime},
				fmt.Sprintf("%s\t%s\t%s\t%d", m.Status, level, where, m.Since))
		}
		return nil
	}
	// Without -dups, entries come without counts and print as before.
	list, tree, stat := browse.ListDups, browse.TreeDups, cat.StatDups
	if !*dups {
		list = func(ctx context.Context, cat catalog.Catalog, p string, _ catalog.DuplicateSpec, after string, page int) iter.Seq2[catalog.DupEntry, error] {
			return uncounted(browse.List(ctx, cat, p, after, page))
		}
		tree = func(ctx context.Context, cat catalog.Catalog, p string, _ catalog.DuplicateSpec, page int) iter.Seq2[catalog.DupEntry, error] {
			return uncounted(browse.Tree(ctx, cat, p, page))
		}
		stat = func(ctx context.Context, p string, _ catalog.DuplicateSpec) (catalog.DupEntry, error) {
			e, err := cat.Stat(ctx, p)
			return catalog.DupEntry{Entry: e}, err
		}
	}
	// keep says whether e passes the filters.
	keep := func(e catalog.DupEntry) bool {
		if !filtered {
			return true
		}
		return e.Counted && (*maxDups < 0 || e.Internal.Min+e.External.Min <= *maxDups) &&
			(*maxExternal < 0 || e.External.Min <= *maxExternal)
	}
	// show prints e, found at p, if it passes the filters. A link gets its
	// status as a fifth column; -dups adds two more.
	show := func(p string, e catalog.DupEntry) (bool, error) {
		if !keep(e) {
			return false, nil
		}
		var tags []string
		if e.Kind == uvsh.Link {
			s, err := browse.ResolveLink(ctx, cat, p, e.Target)
			if err != nil {
				return false, err
			}
			tags = append(tags, "["+s.String()+"]")
		}
		if *dups {
			tags = append(tags, dupCount(e.Counted, e.Internal), dupCount(e.Counted, e.External))
		}
		printEntry(stdout, e.Entry, strings.Join(tags, "\t"))
		return true, nil
	}

	if *recursive {
		first := true
		for e, err := range tree(ctx, cat, dir, spec, *page) {
			if err != nil {
				return err
			}
			p := filepath.Join(dir, filepath.FromSlash(e.Path))
			if first && e.Path != "." {
				p = dir // a non-dir: Tree yields just it, under its base name
			}
			first = false
			if _, err := show(p, e); err != nil {
				return err
			}
		}
		return nil
	}
	if *limit > 0 {
		*page = min(*page, *limit)
	}
	printed := 0
	for e, err := range list(ctx, cat, dir, spec, *after, *page) {
		if errors.Is(err, catalog.ErrNotDir) && printed == 0 {
			if e, err = stat(ctx, dir, spec); err != nil {
				return err
			}
			_, err = show(dir, e)
			return err
		}
		if err != nil {
			return err
		}
		shown, err := show(filepath.Join(dir, e.Path), e)
		if err != nil {
			return err
		}
		if shown {
			if printed++; printed == *limit {
				break
			}
		}
	}
	return nil
}

func uncounted(seq iter.Seq2[uvsh.Entry, error]) iter.Seq2[catalog.DupEntry, error] {
	return func(yield func(catalog.DupEntry, error) bool) {
		for e, err := range seq {
			if !yield(catalog.DupEntry{Entry: e}, err) {
				return
			}
		}
	}
}

// dupCount prints r as "n", or "min-max" when unsure; "-" when not counted.
func dupCount(counted bool, r catalog.Range) string {
	switch {
	case !counted:
		return "-"
	case r.Min == r.Max:
		return fmt.Sprint(r.Min)
	}
	return fmt.Sprintf("%d-%d", r.Min, r.Max)
}
