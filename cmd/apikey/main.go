package main

import (
	"io"
	"os"
)

func main() {
	os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}

func runCLI(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	return 0
}
