# UVSH — Unified Virtual Storage Hub

UVSH is a headless virtual filesystem and metadata catalog for the files you
already have. It walks your storage and records what is there in a catalog
you can browse, without moving or modifying a single file.

> **Status: early development.** The catalog and its command-line tools work
> and are tested, but there is no release yet and the on-disk format may
> still change.

## Principles

- **Never touch the data.** UVSH only reads the storage it indexes;
  everything it knows lives in its own catalog.
- **Browse without touching the disks.** Listing a directory is answered
  from the catalog; the scanned storage can sleep.
- **Constant memory.** Scanning, listing and resolving use memory that depends
  on the depth of a tree, never on how many files it holds.
- **Defaults that run anywhere.** Limits that only matter on some machines
  are options with sensible defaults, not assumptions in the code.

## Commands at a glance

| | |
|---|---|
| `uvsh init` | Create a catalog, or upgrade its schema. |
| `uvsh scan run` | Walk a directory and record every dir, file and symlink in the catalog. Rescans only write what changed; entries that disappeared are marked missing, never deleted. |
| `uvsh scan walk` | Walk and print, without a catalog. |
| `uvsh scan list` | The history of scans: when each ran, how it ended, what it wrote and found missing. |
| `uvsh scan missing` | What a scan found missing, and whether its content was moved, still has a copy, or is gone. |
| `uvsh hash run` | Hash the content of scanned files: their first 64 KiB by default, or whole files. Later runs only hash what is new or changed. |
| `uvsh hash list` | The history of hash runs: what each hashed, how, how long it took and how it ended. |
| `uvsh tree create`, `delete`, `mkdir`, `add`, `cp`, `mv`, `rm` | Make virtual trees: your own folders, kept in the catalog only, holding files from any root. |
| `uvsh ls` | Browse the catalog: a directory, a whole tree (`-R`), or the registered roots and the trees. Symlinks show what they resolve to; `-dups` shows how many copies each file has, and can keep only the files without one. |
| `uvsh find` | The entries of the catalog with a given content (by its digest), with the same content as a file, or with a name. |
| `uvsh version` | Build information. |

## Quick start

Requires Go 1.27 or later. No C compiler: the binary is pure Go.

```sh
make build                                   # bin/uvsh
bin/uvsh init -db sqlite:$HOME/uvsh.db
bin/uvsh scan run -db sqlite:$HOME/uvsh.db ~/Pictures
bin/uvsh hash run -db sqlite:$HOME/uvsh.db
bin/uvsh ls   -db sqlite:$HOME/uvsh.db ~/Pictures/2023
```

`ls` prints one tab-separated line per entry: kind, size, modification time
(UTC), name. Links add their target and what it resolves to:

```
dir	-	2023-08-14T09:12:40Z	Holidays
file	2481733	2023-08-14T09:12:41Z	IMG_0001.jpg
link	-	2024-01-02T18:00:00Z	best -> Holidays/IMG_0042.jpg	[file]
```

## Commands

Every command that uses a catalog takes `-db <backend>:<location>`. The only
backend today is `sqlite`, e.g. `-db sqlite:/data/uvsh/catalog.db`. The global
flag `-log-level debug|info|warn|error` goes before the command.

Exit status: 0 on success, 1 on failure (including a scan that skipped
unreadable entries), 2 on a usage error.

### `uvsh init -db dsn [-partial-size bytes]`

Creates the catalog if needed and applies schema migrations. A catalog made by
a newer uvsh is refused rather than misread.

- `-partial-size bytes`: how much of each file a partial hash covers (default
  65536). It can only change while the catalog holds no hashes, so that all
  partial hashes stay comparable.

### `uvsh scan run -db dsn [-batch n] [-exclude-from file] dir`

Walks `dir` without following symlinks. `dir` is registered as a **root** under
its real path (symlinks in it resolved). A root can't be inside another root,
or contain one.

- `-batch n`: entries written per transaction (default 1000).
- `-exclude-from file`: one pattern per line, `#` starts a comment. A pattern
  without `/` matches a name at any depth (`*.tmp`, `.cache`); with `/` it
  matches the path from the root (`photos/raw`). Patterns follow Go's
  `path.Match`; `\#recycle` matches a name starting with `#`.

A summary goes to stderr: entries seen per kind, entries written or unchanged,
entries newly missing, transactions, elapsed time. Ctrl-C stops the walk and
still commits what was walked. Entries are only marked missing after a scan
that walked the whole tree, and never below a directory that couldn't be read.

### `uvsh scan walk [-exclude-from file] dir`

Walks `dir` as `scan run` does, and prints every entry in the format of `ls`
instead of recording it. It needs no catalog.

### `uvsh scan list -db dsn [-page n] [path]`

Lists the scans of the root holding `path`, or of every root, newest first,
one per line: id, start time, duration, status, counts, root. The status is
`complete` (the whole tree was walked), `incomplete` (interrupted) or
`unfinished` (still running, or the process died). The counts add up dirs,
files and symlinks; `errors` are the paths that couldn't be read.

- `-page n`: scans fetched per catalog query (default 1000).

### `uvsh scan missing -db dsn [-scan id] [-algo name] [-page n] path`

Lists the files that a scan of the root holding `path` found missing and that
are still missing, by default for the root's last complete scan. Each line
says where the file's content is now, judged from sizes and hashes in the
catalog: status, level, path, where.

- `moved`: a file that appeared in that same scan has it (a move or a rename).
- `copied`: a file that was there before still has it.
- `gone`: no present file has it.
- `unknown`: can't tell yet, usually because the files that appeared aren't
  hashed: run `uvsh hash run`, then `scan missing` again.

The level is `same` when full digests match, or `maybe` when only the size
and first bytes do. Empty files and dirs aren't listed.

- `-scan id`: the scan to look at, as `uvsh scan list` lists it.
- `-algo name`: whose hashes to compare (default `sha1`).
- `-page n`: files fetched per catalog query (default 1000).

### `uvsh hash run -db dsn [-full] [-algo name] [-workers n] [-buffer bytes] [-batch n] [dir]`

Hashes the files a scan recorded below `dir`, or in every root, that have no
hash yet or changed since theirs. The files are only read; on Linux their
access time is left as it was when the system allows it.

- `-full`: hash whole files instead of their first bytes (64 KiB, set per
  catalog with `init -partial-size` before anything is hashed). A file no
  longer than that is read whole either way, and `-full` doesn't read it
  again.
- `-algo name`: `sha1` (default) or `sha256`. Each algorithm's hashes are kept
  apart.
- `-workers n`: files read at once (default 1). More can help on SSDs or
  several disks; on one spinning disk it usually doesn't.
- `-buffer bytes`: read size per worker (default 262144).
- `-batch n`: hashes written per transaction (default 1000).

`hash run` trusts the catalog: a file changed on disk since the last scan is
skipped with a warning when read, and hashed after the next scan. Ctrl-C keeps
what was hashed; the next run carries on.

### `uvsh hash list -db dsn [-page n] [path]`

Lists the hash runs of the root holding `path`, or of every root, newest
first, one per line: id, start time, duration, status, options (algorithm,
`partial` or `full`, workers), counts as `hash run` reports them, the dir hashed
relative to its root (`.` for all of it), root. A `hash run` without a dir makes
one run per root. The status is `complete` (every file it had to was read),
`incomplete` (interrupted, or the catalog failed) or `unfinished` (still
running, or the process died).

- `-page n`: runs fetched per catalog query (default 1000).

### `uvsh tree create -db dsn name`, `uvsh tree delete -db dsn [-force] name`

Creates an empty tree, or deletes one. A tree lives in the catalog only:
deleting it leaves the disks, and what the catalog knows of them, as they
are. A name has at least two characters, and no `/` or `:`.

- `-force`: delete the tree even if it holds folders or files, with all of
  them. Without it, only an empty tree is deleted.

### `uvsh tree mkdir -db dsn [-p] tree:/path`

Makes a folder in a tree. A path in a tree is written as the tree's name, a
colon, then the path below its top: `Events:/2023/Japan`. The parent must
already exist, and the folder must not.

- `-p`: make the missing parents too, and accept a folder that already exists.

### `uvsh tree add -db dsn [-force] tree:/folder path...`

Adds files of the catalog to a folder of a tree, under their names on disk.
A folder is copied: a folder of the same name, holding its files and, in
turn, its folders, symlinks left out. Files from different places can share
a name, with each other and with a folder; `ls -ids` tells them apart. A
file that later goes missing from the disk stays in the tree, marked
missing. A file or folder already there is refused.

- `-force`: merge a folder into the one already there, adding only what it
  doesn't hold yet, and skip the files already there. Adding a folder again
  with `-force` brings in what appeared on disk since.

### `uvsh tree cp -db dsn [-force] (tree:/path | -id n) tree:/folder`

Copies a file, or a folder with all it holds, into a folder of any tree, the
same or another: one file can sit in several trees. Names never change, and
each copy is a node of its own, removed or moved without the others. A
folder of the same name, or the same file, already in the destination is
refused.

- `-force`: merge a folder into the one of the same name there, and skip
  the files already there.
- `-id n`: the node to copy, by its id, as `ls -ids` shows it.

To move to another tree, copy, then `tree rm` the original.

### `uvsh tree mv -db dsn [-force] (tree:/path | -id n) tree:/folder`

Moves a file or a folder, with all it holds, into another folder of the same
tree. Names never change. A folder of the same name, or the same file,
already in the destination is refused.

- `-force`: merge a folder into the one of the same name there, and drop a
  file the destination already holds.
- `-id n`: the node to move, by its id, as `ls -ids` shows it.

### `uvsh tree rm -db dsn [-r] (tree:/path | -id n)`

Removes a file or an empty folder from a tree. The disks and what the
catalog knows of them are left as they are.

- `-r`: remove a folder with all it holds.
- `-id n`: the node to remove, by its id.

A path that names several nodes, files sharing a name or a folder and files,
is refused for `cp`, `mv` and `rm`: the candidates are listed as `ls -ids`
lists them, with each file's hash when the catalog has one, to pick one with
`-id`.

### `uvsh ls -db dsn [-page n] [-after name] [-limit n] [-R] [-ids] [-dups [-algo name] [-enforce-name-matching]] [-max-dups n] [-max-external-dups n] [-missing [-since id] [-all]] [path]`

Lists the directory at `path`, in byte order of names. Without a path, lists
the registered roots, then the trees. `path` can be in a tree, as
`tree:/path`: each line then has two more columns, the file's disk path and
`present` or `missing`, both `-` for a folder. A name that is both a
folder's and files' lists the folder; a name of files only lists them all.
The dup flags and `-missing` apply to disk paths only.

- `-ids`: in a tree, add each node's id as a last column.
- `-page n`: entries fetched per catalog query (default 1000). Memory is one
  page per open directory, whatever the directory's size.
- `-after name`: start after the entry named `name`.
- `-limit n`: stop after `n` entries.

A symlink's last column says what opening it would reach, judged from the
catalog and from the link's own root only: `[file]`, `[dir]`, `[dangling]`,
`[loop]` (more than 40 links, as the Linux kernel counts them) or `[outside]`
(outside the root, possibly inside another one). `ls` itself never follows
links.

`-dups` adds two columns: how many duplicates each file has in its own root,
then in the other roots, judged from sizes and hashes in the catalog. A count
is exact (`2`) or, when the catalog can't tell, a range (`0-3`): files of the
same size that aren't hashed, or hashed in a way that can't be compared, may
or may not be copies. A size no other file has, or a digest no other file of
that size has, proves there is none, so even a partial hash can give `0`.
Dirs, links and empty files show `-`.

- `-algo name`: whose hashes to compare (default `sha1`).
- `-enforce-name-matching`: duplicates must also have the same name.
- `-max-dups n`: only list files with at most `n` duplicates known for sure,
  counting both columns. `-max-dups 0` lists what has no known copy anywhere.
- `-max-external-dups n`: the same, counting only other roots.

`-missing` lists instead the files at or below `path` that went missing, in
any scan, and whose content may be lost: `gone`, or `unknown` until hashing
tells. Each line has the file's last known size and time, then status, level
and where its content is now as `uvsh scan missing` prints them, then the scan
that found it missing, newest scan first. It always looks below `path`, and
`path` may itself be missing. `-algo` and `-page` apply.

- `-all`: also list the files whose content was moved or copied.
- `-since id`: only what the scans from that one on found missing, as
  `uvsh scan list` lists them.

### `uvsh find -db dsn [-hash digest | -duplicates path] [-name pattern] [-algo name] [-page n]`

Lists the entries that match every criterion given, at least one, one
absolute path per line.

- `-hash digest`: files whose whole content has `digest`, in hex as `sha1sum`
  or `sha256sum` print it:

      uvsh find -db sqlite:uvsh.db -hash "$(sha1sum photo.jpg | cut -c1-40)"

  Only full hashes are compared, so a file that only has a partial hash can't
  be found; a warning says how many there are, and `hash run -full` brings
  them in. The empty files are found with the digest of nothing.
- `-duplicates path`: the other files with the same content as the file at
  `path`, judged from the hashes in the catalog. Each line starts with two
  more columns: the level, `same` when the file has a full hash, or `maybe`
  when it only has a partial one (then the size and the first bytes match, and
  `hash run -full` can tell); and the place, `internal` for the same root as
  `path`, `external` for another. Files that are missing, or changed since
  their hash, aren't listed. Empty files have no duplicates: they hold no
  content. A file without a hash for the algorithm is an error.
- `-name pattern`: files, dirs and links whose name matches `pattern`, in the
  syntax of scan excludes (`*`, `?`, `[...]`, `\` to escape). With
  `-duplicates`, `-name "$(basename path)"` keeps the copies with the same
  name.
- `-algo name`: the algorithm of `-hash` and `-duplicates` (default `sha1`).
- `-page n`: entries fetched per catalog query (default 1000).

`-hash` and `-duplicates` both describe a content: only one can be given.

## Development

```sh
make check    # gofmt, go vet, go test -race, and a cgo-free build: run before every commit
make e2e      # build a fixture tree (hostile names, links, loops, a fifo...) and check uvsh against it
make bench BENCH_DIR=/some/dir [BENCH_DB=sqlite:/tmp/bench.db] [BENCH_RUNS=3]
```

`make bench` reports, per run: entries seen and written, elapsed time, peak
resident memory and bytes written to disk. Without `BENCH_DB` runs are dry
runs; with it, run 1 records everything and later runs measure an unchanged
rescan.

### Testing on other machines

`cross.mk` builds for other platforms and runs the same checks remotely over
ssh. Copy `local.mk.example` to `local.mk` (untracked) and list your machines
in `DEPLOY_HOST`; each one's platform is detected.

```sh
make -f cross.mk cross          # build for TARGET_GOOS/GOARCH (default linux/arm/v7)
make -f cross.mk e2e            # deploy, rebuild the fixture, run the e2e checks on every host
make -f cross.mk test-remote    # run the unit tests on every host
make -f cross.mk bench          # the bench, on every host
```

## License

MIT, see [LICENSE](LICENSE).
