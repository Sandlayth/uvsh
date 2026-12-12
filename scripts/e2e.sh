#!/bin/sh
# Run uvsh against a fixture built by mkfixture.sh: catalog lifecycle checks,
# then scan counts compared with the fixture's expected file.
#
#   e2e.sh UVSH_BINARY FIXTURE_DIR
set -eu

[ $# -eq 2 ] || { echo "usage: $0 UVSH_BINARY FIXTURE_DIR" >&2; exit 2; }
UVSH=$1
DIR=$2
. "$DIR/expected" # defines user_is_root, dirs, files, links, other, dirs_excluded, files_excluded
errors=$((1 - user_is_root)) # the locked dir is only unreadable for non-root

failures=0

# check NAME WANT SUMMARY KEY
check() {
	got=$(printf '%s\n' "$3" | sed -n "s/.* $4=\([0-9]*\).*/\1/p")
	if [ "$got" = "$2" ]; then
		echo "ok   $1: $4=$got"
	else
		echo "FAIL $1: $4=$got, want $2"
		failures=$((failures + 1))
	fi
}

# expect NAME CMD...: run CMD, record ok/FAIL by its exit status.
expect() {
	name=$1
	shift
	if "$@"; then
		echo "ok   $name"
	else
		echo "FAIL $name"
		failures=$((failures + 1))
	fi
}

has_schema() { printf '%s\n' "$1" | grep -q 'schema v[0-9]'; }
no_wal_files() { [ ! -e "$1-wal" ] && [ ! -e "$1-shm" ]; }
fails() { ! "$@" >/dev/null 2>&1; }

# Catalog lifecycle. Files live in the fixture dir so -clean removes them.
db=$DIR/catalog.db
out=$("$UVSH" init -db "sqlite:$db" 2>&1) || true
expect "init creates catalog" has_schema "$out"
out=$("$UVSH" init -db "sqlite:$db" 2>&1) || true
expect "init reopens catalog" has_schema "$out"
expect "no WAL files left after close" no_wal_files "$db"

race=$DIR/race.db
i=1
while [ "$i" -le 6 ]; do
	"$UVSH" init -db "sqlite:$race" >"$DIR/race.$i.out" 2>&1 &
	i=$((i + 1))
done
wait
ok_inits=$(grep -l 'schema v[0-9]' "$DIR"/race.*.out | wc -l | tr -d ' ')
rm -f "$DIR"/race.*.out
expect "6 concurrent inits on a fresh catalog ($ok_inits ok)" [ "$ok_inits" = 6 ]

expect "unsupported backend rejected" fails "$UVSH" init -db nosuch:x
expect "dsn without backend rejected" fails "$UVSH" init -db "$db"

summary=$("$UVSH" scan walk "$DIR/tree" 2>&1 >/dev/null | grep 'scan complete' || true)
echo "$summary"
check "full scan" "$dirs" "$summary" dirs
check "full scan" "$files" "$summary" files
check "full scan" "$links" "$summary" links
check "full scan" "$other" "$summary" other
check "full scan" "$errors" "$summary" errors

summary=$("$UVSH" scan walk -exclude-from "$DIR/excludes" "$DIR/tree" 2>&1 >/dev/null | grep 'scan complete' || true)
echo "$summary"
check "with excludes" "$dirs_excluded" "$summary" dirs
check "with excludes" "$files_excluded" "$summary" files

# Recording into the catalog: the first scan writes every dir and file, an
# unchanged rescan writes nothing.
summary=$("$UVSH" scan run -db "sqlite:$db" -batch 5 "$DIR/tree" 2>&1 >/dev/null | grep 'scan complete' || true)
echo "$summary"
check "record" "$dirs" "$summary" dirs_written
check "record" "$files" "$summary" files_written
check "record" "$links" "$summary" links_written
check "record" "$errors" "$summary" errors

summary=$("$UVSH" scan run -db "sqlite:$db" -batch 5 "$DIR/tree" 2>&1 >/dev/null | grep 'scan complete' || true)
echo "$summary"
check "rescan" 0 "$summary" dirs_written
check "rescan" 0 "$summary" files_written
check "rescan" "$files" "$summary" files_unchanged
check "rescan" 0 "$summary" links_written
check "rescan" "$links" "$summary" links_unchanged

# The tree is now a registered root: nothing inside or around it may be one.
overlap_refused() { "$UVSH" scan run -db "sqlite:$db" "$1" 2>&1 >/dev/null | grep -q 'overlaps the registered root'; }
expect "root inside a root refused" overlap_refused "$DIR/tree/photos"
expect "root containing a root refused" overlap_refused "$DIR"

# Browsing: ls must list what find sees directly in each dir (everything but
# other kinds, which aren't recorded). One line per entry, even for hostile
# names, so lines count entries.
children() { find "$1/." ! -name . -prune \( -type f -o -type d -o -type l \) -exec printf '.' \; 2>/dev/null | wc -c | tr -d ' '; }
for d in "" /names /photos/2023 /deep/a/b/c/d/e/f/g/h /links /special /locked; do
	want=$(children "$DIR/tree$d")
	got=$("$UVSH" ls -db "sqlite:$db" "$DIR/tree$d" 2>/dev/null | wc -l | tr -d ' ')
	expect "ls tree$d lists $want entries (got $got)" [ "$got" = "$want" ]
done
same_pages() { [ "$("$UVSH" ls -db "sqlite:$db" -page 1 "$1")" = "$("$UVSH" ls -db "sqlite:$db" "$1")" ]; }
expect "ls -page 1 matches one page (tree)" same_pages "$DIR/tree"
expect "ls -page 1 matches one page (names)" same_pages "$DIR/tree/names"
real=$(cd "$DIR/tree" && pwd -P)
roots=$("$UVSH" ls -db "sqlite:$db" 2>/dev/null || true)
expect "ls lists the one root" [ "$(printf '%s\n' "$roots" | cut -f4)" = "$real" ]

# Round trip: the catalog must hold exactly what the walker saw, entry for
# entry and in the same order (minus what isn't recorded yet).
same() { cmp -s "$1" "$2" || { diff "$1" "$2" | head -20; return 1; }; }
"$UVSH" scan walk "$DIR/tree" 2>/dev/null | grep -v '^other	' >"$DIR/walk.out" || true
# ls adds a [status] column to links, which the walker can't know.
tab=$(printf '\t')
"$UVSH" ls -db "sqlite:$db" -R "$DIR/tree" 2>&1 | sed "s/$tab\[[a-z]*\]\$//" >"$DIR/tree.out" || true
"$UVSH" ls -db "sqlite:$db" -R -page 1 "$DIR/tree" 2>&1 | sed "s/$tab\[[a-z]*\]\$//" >"$DIR/tree.page1.out" || true
expect "ls -R matches scan walk ($(wc -l <"$DIR/walk.out" | tr -d ' ') lines)" same "$DIR/walk.out" "$DIR/tree.out"
expect "ls -R -page 1 matches one page" same "$DIR/tree.out" "$DIR/tree.page1.out"

# What each fixture link resolves to, judged from its own root.
statuses=$("$UVSH" ls -db "sqlite:$db" "$DIR/tree/links" 2>/dev/null | awk -F'\t' '{ sub(/ -> .*/, "", $4); print $4, $5 }')
want_statuses='absolute [outside]
chain-1 [file]
chain-2 [file]
dangling [dangling]
loop-a [loop]
loop-b [loop]
to-dir [dir]
to-file [file]
to-outside [outside]'
expect "ls shows each link's status" [ "$statuses" = "$want_statuses" ]

exits_1() { "$@" >/dev/null 2>&1 && return 1; [ $? -eq 1 ]; }
expect "ls of a path not in the catalog exits 1" exits_1 "$UVSH" ls -db "sqlite:$db" "$DIR/tree/nope"

# Hashing: every recorded file once, then nothing until one changes. Bytes
# read are the first 64 KiB of each file, or all of them with -full.
recorded_bytes() { find "$DIR/tree" -type f -exec sh -c 'for f; do head -c "$0" "$f"; done' "$1" {} + 2>/dev/null | wc -c | tr -d ' '; }
summary=$("$UVSH" hash run -db "sqlite:$db" 2>&1 | grep 'hash complete' || true)
echo "$summary"
check "hash" "$files" "$summary" hashed
check "hash" 0 "$summary" errors
check "hash" "$(recorded_bytes 65536)" "$summary" bytes
summary=$("$UVSH" hash run -db "sqlite:$db" 2>&1 | grep 'hash complete' || true)
check "rehash" 0 "$summary" hashed
# Only blob.bin's first bytes are hashed, but no other file has its size.
blob_dups=$("$UVSH" ls -db "sqlite:$db" -dups "$real/big/blob.bin" 2>/dev/null | cut -f5,6)
expect "ls -dups: blob.bin has no copy, by its size" [ "$blob_dups" = "$(printf '0\t0')" ]

# Files of at most 64 KiB were read whole, so -full only has big/blob.bin
# left. hash trusts the catalog: a file changed since the scan is only noticed
# when read, and waits for the next scan.
printf x >>"$DIR/tree/big/blob.bin"
summary=$("$UVSH" hash run -db "sqlite:$db" -full -workers 4 2>&1 | grep 'hash complete' || true)
echo "$summary"
check "hash -full" 0 "$summary" hashed
check "hash -full" 1 "$summary" changed
"$UVSH" scan run -db "sqlite:$db" "$DIR/tree" >/dev/null 2>&1 || true
summary=$("$UVSH" hash run -db "sqlite:$db" -full "$DIR/tree/big" 2>&1 | grep 'hash complete' || true)
echo "$summary"
check "hash -full after rescanning" 1 "$summary" hashed
check "hash -full after rescanning" "$(wc -c <"$DIR/tree/big/blob.bin" | tr -d ' ')" "$summary" bytes
expect "hash of a dir not in the catalog exits 1" exits_1 "$UVSH" hash run -db "sqlite:$db" "$DIR"

# find -duplicates lists the other files sha1sum gives the same digest. Every
# file is fully hashed by now, so all of them are "same".
sums=$DIR/sums
find "$real" -type f -exec sha1sum {} + 2>/dev/null | sort >"$sums" || true
dups_match() {
	want=$(grep "^$(sha1sum "$1" | cut -c1-40) " "$sums" | cut -c43- | grep -vxF "$1" | sed 's/^/same	internal	/' | sort)
	got=$("$UVSH" find -db "sqlite:$db" -duplicates "$1" 2>/dev/null | sort)
	[ "$got" = "$want" ]
}
for f in $(find "$real/photos" "$real/docs" "$real/big" "$real/.thumbnails" -type f ! -size 0); do
	expect "find -duplicates ${f#"$real"/}" dups_match "$f"
done
img=$real/photos/2023/japan/img_0001.jpg
expect "find -duplicates of img_0001.jpg finds its copy" [ "$("$UVSH" find -db "sqlite:$db" -duplicates "$img" 2>/dev/null | cut -f3)" = "$real/photos/2023/copy_of_0001.jpg" ]
expect "find -duplicates -name drops the copy" [ -z "$("$UVSH" find -db "sqlite:$db" -duplicates "$img" -name img_0001.jpg 2>/dev/null)" ]
empty_warned() { "$UVSH" find -db "sqlite:$db" -duplicates "$real/docs/empty.txt" 2>&1 >/dev/null | grep -q 'empty file'; }
expect "find -duplicates of an empty file warns" empty_warned

# find -hash lists the files sha1sum gives that digest, empty ones included.
find_hash_match() {
	sum=$(sha1sum "$1" | cut -c1-40)
	want=$(grep "^$sum " "$sums" | cut -c43- | sort)
	got=$("$UVSH" find -db "sqlite:$db" -hash "$sum" 2>/dev/null | sort)
	[ "$got" = "$want" ]
}
expect "find -hash of img_0001.jpg's digest" find_hash_match "$real/photos/2023/japan/img_0001.jpg"
expect "find -hash of the empty digest" find_hash_match "$real/docs/empty.txt"
no_warning() { [ -z "$("$UVSH" find -db "sqlite:$db" -hash "$(sha1sum "$real/docs/empty.txt" | cut -c1-40)" 2>&1 >/dev/null)" ]; }
expect "find warns of nothing once every file is fully hashed" no_warning
# find -name matches names as find(1) does, whatever the kind.
find_name_match() {
	want=$(find "$real" -name "$1" 2>/dev/null | sort)
	got=$("$UVSH" find -db "sqlite:$db" -name "$1" 2>/dev/null | sort)
	[ -n "$got" ] && [ "$got" = "$want" ]
}
expect "find -name 'img_*.jpg' matches find(1)" find_name_match 'img_*.jpg'
expect "find -name '2*' matches find(1)" find_name_match '2*'

# ls -R -max-dups 0 lists the non-empty files whose digest no other file has.
find "$real" -type f ! -size 0 -exec sha1sum {} + 2>/dev/null | sort >"$sums.nonempty" || true
want_unique=$(cut -c1-40 "$sums.nonempty" | uniq -u | wc -l | tr -d ' ')
unique=$("$UVSH" ls -db "sqlite:$db" -R -max-dups 0 "$real" 2>/dev/null || true)
expect "ls -R -max-dups 0 lists the $want_unique files with a digest of their own" [ "$(printf '%s\n' "$unique" | grep -c "	0	0$")" = "$want_unique" ]
expect "ls -R -max-dups 0 lists nothing else" [ "$(printf '%s\n' "$unique" | wc -l | tr -d ' ')" = "$want_unique" ]
copy_dups=$("$UVSH" ls -db "sqlite:$db" -dups "$real/photos/2023/copy_of_0001.jpg" 2>/dev/null | cut -f5,6)
expect "ls -dups: copy_of_0001.jpg has one copy, in its root" [ "$copy_dups" = "$(printf '1\t0')" ]

# Deleting and renaming on disk: a complete rescan marks exactly what's gone
# as missing, and the catalog matches the disk again.
gone=$(find "$DIR/tree/deep" | wc -l | tr -d ' ')
victim=$real/photos/2023/copy_of_0001.jpg # japan/img_0001.jpg has the same bytes
rm -rf "$DIR/tree/deep" && rm -f "$victim"
mv "$real/docs/readme.txt" "$real/docs/readme-renamed.txt"
summary=$("$UVSH" scan run -db "sqlite:$db" "$DIR/tree" 2>&1 >/dev/null | grep 'scan complete' || true)
echo "$summary"
check "rescan after deleting" $((gone + 2)) "$summary" missing
check "rescan after deleting" 1 "$summary" files_written

# missing says where each missing file's content is now; the renamed file
# only counts as moved once its new path is hashed.
missing_line() { "$UVSH" scan missing -db "sqlite:$db" "$real" 2>/dev/null | grep -qxF "$1"; }
expect "missing: readme.txt unknown before hashing" missing_line "$(printf 'unknown\t-\t%s\t-' "$real/docs/readme.txt")"
"$UVSH" hash run -db "sqlite:$db" >/dev/null 2>&1 || true
expect "missing: readme.txt moved" missing_line "$(printf 'moved\tsame\t%s\t%s' "$real/docs/readme.txt" "$real/docs/readme-renamed.txt")"
expect "missing: copy_of_0001.jpg copied" missing_line "$(printf 'copied\tsame\t%s\t%s' "$victim" "$real/photos/2023/japan/img_0001.jpg")"
expect "missing: leaf.txt gone" missing_line "$(printf 'gone\t-\t%s\t-' "$real/deep/a/b/c/d/e/f/g/h/leaf.txt")"
expect "missing lists the 3 files, not the dirs" [ "$("$UVSH" scan missing -db "sqlite:$db" "$real" 2>/dev/null | wc -l | tr -d ' ')" = 3 ]

# ls -missing keeps only what may be lost: leaf.txt; readme.txt moved and
# copy_of_0001.jpg has a copy.
lost() { "$UVSH" ls -db "sqlite:$db" -missing "$@" "$real" 2>/dev/null | wc -l | tr -d ' '; }
expect "ls -missing lists only leaf.txt" [ "$(lost)" = 1 ]
expect "ls -missing -all lists the 3 files" [ "$(lost -all)" = 3 ]
expect "ls of a deleted dir exits 1" exits_1 "$UVSH" ls -db "sqlite:$db" "$DIR/tree/deep"
"$UVSH" scan walk "$DIR/tree" 2>/dev/null | grep -v '^other	' >"$DIR/walk.out" || true
"$UVSH" ls -db "sqlite:$db" -R "$DIR/tree" 2>&1 | sed "s/$tab\[[a-z]*\]\$//" >"$DIR/tree.out" || true
expect "ls -R matches scan walk after deleting" same "$DIR/walk.out" "$DIR/tree.out"
summary=$("$UVSH" scan run -db "sqlite:$db" "$DIR/tree" 2>&1 >/dev/null | grep 'scan complete' || true)
check "rescan of what's left" 0 "$summary" missing
expect "ls -missing still lists leaf.txt after another scan" [ "$(lost)" = 1 ]
newest=$("$UVSH" scan list -db "sqlite:$db" "$real" 2>/dev/null | head -n 1 | cut -f1)
expect "ls -missing -since the newest scan lists nothing" [ "$(lost -since "$newest")" = 0 ]

# Every scan recorded above is kept, newest first, with what it found.
scans=$("$UVSH" scan list -db "sqlite:$db" "$DIR/tree" 2>/dev/null || true)
expect "scans lists the 5 scans of the tree" [ "$(printf '%s\n' "$scans" | wc -l | tr -d ' ')" = 5 ]
expect "scans are all complete" [ "$(printf '%s\n' "$scans" | cut -f4 | sort -u)" = complete ]
check "scans: the one after deleting" $((gone + 2)) " $(printf '%s\n' "$scans" | sed -n 2p | cut -f5)" missing
check "scans: the one after deleting" "$errors" " $(printf '%s\n' "$scans" | sed -n 2p | cut -f5)" errors

# Every hash run too, the one that couldn't start left out.
runs=$("$UVSH" hash list -db "sqlite:$db" "$real" 2>/dev/null || true)
run() { printf '%s\n' "$runs" | sed -n "$1p"; }
expect "hash list lists the 5 runs" [ "$(printf '%s\n' "$runs" | wc -l | tr -d ' ')" = 5 ]
expect "hash runs are all complete" [ "$(printf '%s\n' "$runs" | cut -f4 | sort -u)" = complete ]
expect "first hash run: partial, every file" [ "$(run 5 | cut -f5,7)" = "$(printf 'sha1 partial workers=1\t.')" ]
check "first hash run" "$files" " $(run 5 | cut -f6)" hashed
check "hash -full -workers 4 run" 1 " $(run 3 | cut -f6)" changed
expect "hash -full -workers 4 run: its options" [ "$(run 3 | cut -f5)" = "sha1 full workers=4" ]
expect "hash -full big run: its dir" [ "$(run 2 | cut -f7)" = big ]

# Trees: made in the catalog only, listed after the roots.
"$UVSH" tree create -db "sqlite:$db" Events 2>/dev/null || true
"$UVSH" tree mkdir -db "sqlite:$db" -p Events:/2023/Japan 2>/dev/null || true
expect "tree mkdir of an existing folder exits 1" exits_1 "$UVSH" tree mkdir -db "sqlite:$db" Events:/2023
expect "ls lists the tree after the root" [ "$("$UVSH" ls -db "sqlite:$db" 2>/dev/null | cut -f1,4 | tail -n 1)" = "$(printf 'tree\tEvents:')" ]
"$UVSH" tree add -db "sqlite:$db" Events:/2023/Japan "$real/photos" "$real/docs/readme-renamed.txt" 2>/dev/null || true
expect "tree add of a folder already there exits 1" exits_1 "$UVSH" tree add -db "sqlite:$db" Events:/2023/Japan "$real/photos"
expect "tree add -force merges it" "$UVSH" tree add -db "sqlite:$db" -force Events:/2023/Japan "$real/photos"
# A copied folder holds what the disk folder held, its links left out; its
# folders are dated when copied.
"$UVSH" ls -db "sqlite:$db" -R "$real/photos" 2>/dev/null | grep -v '^link' | cut -f1,2,4 >"$DIR/photos.out" || true
"$UVSH" ls -db "sqlite:$db" -R Events:/2023/Japan/photos 2>/dev/null | cut -f1,2,4 >"$DIR/tree-photos.out" || true
expect "ls -R of photos lists more than photos itself" [ "$(wc -l <"$DIR/photos.out" | tr -d ' ')" -gt 1 ]
expect "ls -R of a copied folder matches ls -R on disk" same "$DIR/photos.out" "$DIR/tree-photos.out"
expect "ls in a tree shows the file's disk path" [ "$("$UVSH" ls -db "sqlite:$db" Events:/2023/Japan/readme-renamed.txt 2>/dev/null | cut -f5,6)" = "$(printf '%s\tpresent' "$real/docs/readme-renamed.txt")" ]
"$UVSH" tree mkdir -db "sqlite:$db" Events:/2024 2>/dev/null || true
"$UVSH" tree mv -db "sqlite:$db" Events:/2023/Japan/photos Events:/2024 2>/dev/null || true
"$UVSH" ls -db "sqlite:$db" -R Events:/2024/photos 2>/dev/null | cut -f1,2,4 >"$DIR/moved.out" || true
expect "tree mv moves a folder with all it holds" same "$DIR/photos.out" "$DIR/moved.out"
"$UVSH" tree create -db "sqlite:$db" Albums 2>/dev/null || true
"$UVSH" tree cp -db "sqlite:$db" Events:/2024/photos Albums: 2>/dev/null || true
"$UVSH" ls -db "sqlite:$db" -R Albums:/photos 2>/dev/null | cut -f1,2,4 >"$DIR/copied.out" || true
expect "tree cp copies a folder into another tree" same "$DIR/photos.out" "$DIR/copied.out"
expect "tree rm of a folder that holds files exits 1" exits_1 "$UVSH" tree rm -db "sqlite:$db" Events:/2024
"$UVSH" tree rm -db "sqlite:$db" -r Events:/2024 2>/dev/null || true
expect "tree rm -r removes it" exits_1 "$UVSH" ls -db "sqlite:$db" Events:/2024
expect "tree delete of a tree with folders exits 1" exits_1 "$UVSH" tree delete -db "sqlite:$db" Events
"$UVSH" tree delete -db "sqlite:$db" -force Events 2>/dev/null || true
"$UVSH" tree delete -db "sqlite:$db" -force Albums 2>/dev/null || true
expect "tree delete removes it" [ "$("$UVSH" ls -db "sqlite:$db" 2>/dev/null | cut -f1 | sort -u)" = root ]

[ "$failures" -eq 0 ] || { echo "$failures check(s) failed" >&2; exit 1; }
echo "all checks passed"
