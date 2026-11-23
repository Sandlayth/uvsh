package digest

import "syscall"

// Reading a file would otherwise update its access time.
const noatime = syscall.O_NOATIME
