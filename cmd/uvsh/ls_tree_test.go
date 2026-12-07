package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestLsTreeUsage(t *testing.T) {
	runCLICases(t, []cliCase{
		{name: "rejects -dups", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-dups", "Events:"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects -missing", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-missing", "Events:"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects -algo", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-algo", "sha1", "Events:"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
		{name: "rejects -ids on disk", args: []string{"uvsh", "ls", "-db", "sqlite:x.db", "-ids", "/data"}, wantErr: errUsage, wantStderr: "usage: uvsh ls"},
	})
}

func TestLsTree(t *testing.T) {
	root, dsn := scannedTree(t)
	must(t, tree(t, "create", "-db", dsn, "Events"))
	must(t, tree(t, "mkdir", "-db", dsn, "Events:/2023"))
	must(t, tree(t, "add", "-db", dsn, "Events:/2023", root+"/a.txt", root+"/sub", root+"/sub/b.txt"))
	must(t, tree(t, "mkdir", "-db", dsn, "Events:/2023/b.txt"))
	must(t, tree(t, "add", "-db", dsn, "Events:", root+"/z.txt"))
	stamp := "2023-01-15T12:30:00Z"
	file := func(size, name, source, status string) string {
		return "file\t" + size + "\t" + stamp + "\t" + name + "\t" + root + "/" + source + "\t" + status + "\n"
	}
	// A folder's line ends with its name, then "-" twice.
	folder := `dir\t-\t[0-9T:-]+Z\t`

	for _, tt := range []struct {
		name string
		args []string
		want string // a regexp
	}{
		{"a folder", []string{"Events:/2023"}, "^" + regexp.QuoteMeta(file("3", "a.txt", "a.txt", "present")+file("1", "b.txt", "sub/b.txt", "present")) +
			folder + "b.txt\t-\t-\n" + folder + "sub\t-\t-\n$"},
		{"one per page", []string{"-page", "1", "-limit", "2", "Events:/2023"}, "^" + regexp.QuoteMeta(file("3", "a.txt", "a.txt", "present")+file("1", "b.txt", "sub/b.txt", "present")) + "$"},
		{"after a name the file and the folder share", []string{"-page", "1", "-after", "b.txt", "Events:/2023"}, "^" + folder + "sub\t-\t-\n$"},
		{"a copied folder", []string{"Events:/2023/sub"}, "^" + regexp.QuoteMeta(file("1", "b.txt", "sub/b.txt", "present")) + "$"},
		{"a file", []string{"Events:/z.txt"}, "^" + regexp.QuoteMeta(file("2", "z.txt", "z.txt", "present")) + "$"},
		{"a name of a file and a folder lists the folder", []string{"Events:/2023/b.txt"}, "^$"},
		{"ids", []string{"-ids", "Events:/z.txt"}, "^" + regexp.QuoteMeta(strings.TrimSuffix(file("2", "z.txt", "z.txt", "present"), "\n")) + "\t[0-9]+\n$"},
		{"recursive on a file", []string{"-R", "Events:/z.txt"}, "^" + regexp.QuoteMeta(file("2", "z.txt", "z.txt", "present")) + "$"},
		{"recursive", []string{"-R", "Events:/2023"}, "^" + folder + "\\.\t-\t-\n" + regexp.QuoteMeta(file("3", "a.txt", "a.txt", "present")+file("1", "b.txt", "sub/b.txt", "present")) +
			folder + "b.txt\t-\t-\n" + folder + "sub\t-\t-\n" + regexp.QuoteMeta(file("1", "sub/b.txt", "sub/b.txt", "present")) + "$"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ls(t, append([]string{"-db", dsn}, tt.args...)...)
			if err != nil {
				t.Fatalf("ls: %v", err)
			}
			if !regexp.MustCompile(tt.want).MatchString(got) {
				t.Errorf("stdout =\n%s\nwant to match\n%s", got, tt.want)
			}
		})
	}

	// Without a folder of that name, every file of it is listed.
	other := filepath.Join(filepath.Dir(root), "other")
	must(t, os.Mkdir(other, 0o755))
	must(t, os.WriteFile(filepath.Join(other, "a.txt"), []byte("other"), 0o644))
	var stdout, stderr bytes.Buffer
	if err := run(t.Context(), []string{"uvsh", "scan", "run", "-db", dsn, other}, &stdout, &stderr); err != nil {
		t.Fatalf("scan: %v, stderr = %q", err, stderr.String())
	}
	must(t, tree(t, "add", "-db", dsn, "Events:/2023", other+"/a.txt"))
	got, err := ls(t, "-db", dsn, "Events:/2023/a.txt")
	if lines := strings.Split(got, "\n"); err != nil || len(lines) != 3 || lines[0]+"\n" != file("3", "a.txt", "a.txt", "present") ||
		!strings.HasSuffix(lines[1], "\ta.txt\t"+other+"/a.txt\tpresent") {
		t.Errorf("ls Events:/2023/a.txt = %q, %v; want both files, in the order added", got, err)
	}

	// a.txt goes missing: its nodes stay, marked so.
	must(t, os.Remove(filepath.Join(root, "a.txt")))
	if err := run(t.Context(), []string{"uvsh", "scan", "run", "-db", dsn, root}, &stdout, &stderr); err != nil {
		t.Fatalf("rescan: %v, stderr = %q", err, stderr.String())
	}
	got, err = ls(t, "-db", dsn, "Events:/2023/a.txt")
	if lines := strings.SplitAfter(got, "\n"); err != nil || len(lines) != 3 || lines[0] != file("3", "a.txt", "a.txt", "missing") {
		t.Errorf("after a.txt went missing: ls = %q, %v", got, err)
	}
}
