package vocab

// SourceMaxBytes bounds one source file a front end reads, so no file of the
// target fills the memory. The largest generated sources hold a few MiB.
const SourceMaxBytes int64 = 128 << 20
