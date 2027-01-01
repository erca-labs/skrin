package main

import (
	"fmt"
	"os"

	laravel "go.laravel.com"

	"app/bootstrap"
	"app/datadir"
)

func main() {
	if err := datadir.LoadKey(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	// Before Prepare, which would make a new key in an empty state folder.
	if err := datadir.LoadDatabase(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(os.Args) > 1 && os.Args[1] == "box" {
		if err := datadir.Prepare(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}

	laravel.Run(bootstrap.Options())
}
