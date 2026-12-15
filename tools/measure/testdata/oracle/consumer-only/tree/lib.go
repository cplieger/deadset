package lib

// Exported is reported dead, and only a consumer of the library calls it.
func Exported() int { return 1 }
