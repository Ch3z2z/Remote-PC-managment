// patchcheck is a local, read-only catalog integrity utility.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"rmm.local/server/internal/patches"
	"time"
)

func main() {
	root := flag.String("catalog", "", "local administrator-controlled catalog directory")
	id := flag.String("id", "", "approved package ID")
	report := flag.Bool("json", false, "emit a local JSON integrity report")
	flag.Parse()
	if *root == "" || *id == "" || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	digest, err := patches.Audit(*root, *id)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *report {
		if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"format": "station-patch-audit-v1", "id": *id, "sha256": digest, "checked_at": time.Now().UTC(), "integrity": "match"}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	fmt.Printf("SHA-256 matches: %s\n", digest)
	fmt.Println("Integrity only; publisher signature and authorization must be verified separately. Nothing was executed.")
}
