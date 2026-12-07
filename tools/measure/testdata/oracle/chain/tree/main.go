package main

import "strings"

func main() {}

func a() string {
	return b()
}

func b() string {
	return strings.ToUpper("b")
}
