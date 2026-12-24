// Command wordlists builds the word lists: see README.md.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func run() error {
	pin := flag.Bool("pin", false, "write the checksums that are seen into sources.json where there is none")
	only := flag.String("only", "", "ids of sources, or tags of languages, with commas; empty for all")
	accept := flag.Bool("accept", false, "with build: write the digest of what was built into RELEASE")
	flag.Parse()
	ss, err := readSources()
	if err != nil {
		return err
	}
	pick := func(id string) bool { return *only == "" || slices.Contains(strings.Split(*only, ","), id) }
	switch flag.Arg(0) {
	case "build":
		return build(ss, pick, "dist", *accept)
	case "verify":
		return verify("dist")
	case "dump":
		return dump("dist/"+filepath.Base(flag.Arg(1))+".awl", os.Stdout)
	case "extract":
		return extract(ss, pick, *pin)
	case "fetch":
		return fetch(ss, pick, *pin)
	}
	return fmt.Errorf("usage: wordlists [-pin] [-accept] [-only a,b] fetch|extract|build|verify|dump LANGUAGE")
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "wordlists:", err)
		os.Exit(1)
	}
}
