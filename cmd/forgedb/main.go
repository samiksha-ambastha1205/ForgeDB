package main

import (
	"flag"
	"fmt"
	"os"

	"forgedb"
	"forgedb/internal/shell"
)

func main() {
	dir := flag.String("db", "forgedb-data", "database directory")
	file := flag.String("f", "", "run a SQL script")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "unexpected positional arguments")
		os.Exit(2)
	}
	if err := run(*dir, *file); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(dir, file string) (err error) {
	input := os.Stdin
	if file != "" {
		input, err = os.Open(file)
		if err != nil {
			return err
		}
		defer input.Close()
	}
	db, err := forgedb.Open(dir)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := db.Close(); err == nil {
			err = closeErr
		}
	}()
	stat, statErr := input.Stat()
	interactive := file == "" && statErr == nil && stat.Mode()&os.ModeCharDevice != 0
	return shell.Run(db, input, os.Stdout, os.Stderr, shell.Options{Interactive: interactive, Timing: true})
}
