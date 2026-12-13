package digest

import "syscall"

// os.Root opens files with openat without O_LARGEFILE, unlike os.Open: a
// 32-bit kernel then refuses any file past 2 GiB with EOVERFLOW. It is 0
// where files are always large.
const largefile = syscall.O_LARGEFILE
