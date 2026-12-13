// station-local is a manually launched, interactive local utility, separate
// from the network-facing Station agent. It never accepts remote jobs.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"rmm.local/server/internal/localtools"
	"runtime"
	"strings"
)

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: station-local snapshot -root DIRECTORY -label LABEL -out FILE | apps -catalog FILE")
	}
	switch args[0] {
	case "snapshot":
		f := flag.NewFlagSet("snapshot", flag.ContinueOnError)
		root := f.String("root", "", "directory selected locally")
		label := f.String("label", "", "display name (not a private path)")
		out := f.String("out", "", "new JSON file")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if *root == "" || *out == "" || f.NArg() != 0 {
			return errors.New("root, label and out required")
		}
		fmt.Fprintln(os.Stderr, "This exports filenames, sizes and timestamps, not content. Review the JSON before sharing. Type YES to continue:")
		r := bufio.NewScanner(os.Stdin)
		if !r.Scan() || r.Text() != "YES" {
			return errors.New("cancelled")
		}
		s, e := localtools.Scan(*root, *label)
		if e != nil {
			return e
		}
		b, e := json.MarshalIndent(s, "", "  ")
		if e != nil {
			return e
		}
		if len(b) > 4<<20 {
			return errors.New("snapshot exceeds 4 MiB; choose a smaller directory")
		}
		file, e := os.OpenFile(*out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		_, e = file.Write(b)
		ce := file.Close()
		if e == nil {
			e = ce
		}
		if e != nil {
			_ = os.Remove(*out)
			return e
		}
		fmt.Println("Snapshot saved locally:", *out)
		return nil
	case "apps":
		f := flag.NewFlagSet("apps", flag.ContinueOnError)
		catalog := f.String("catalog", "", "local allowlist JSON")
		if e := f.Parse(args[1:]); e != nil {
			return e
		}
		if *catalog == "" || f.NArg() != 0 {
			return errors.New("local catalog required")
		}
		return apps(*catalog, os.Stdin, os.Stdout)
	default:
		return errors.New("unknown operation")
	}
}
func apps(catalog string, in io.Reader, out io.Writer) error {
	f, e := os.Open(catalog)
	if e != nil {
		return e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 65537))
	if e != nil {
		return e
	}
	if len(b) > 65536 {
		return errors.New("catalog too large")
	}
	var allowed map[string]string
	if e = json.Unmarshal(b, &allowed); e != nil {
		return e
	}
	if len(allowed) == 0 || len(allowed) > 100 {
		return errors.New("catalog must have 1–100 entries")
	}
	for id, p := range allowed {
		if id == "" || strings.ContainsAny(id, " \t\r\n") || !filepath.IsAbs(p) || strings.ContainsAny(p, "\x00\r\n") || (runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(p), ".exe")) {
			return errors.New("catalog requires simple IDs and absolute executable paths")
		}
	}
	fmt.Fprintln(out, "LOCAL ONLY. Commands: list, open ID, close ID, quit. No remote input. Close terminates only a process started in this session and may lose unsaved work.")
	type running struct {
		cmd  *exec.Cmd
		done chan struct{}
	}
	active := map[string]running{}
	s := bufio.NewScanner(in)
	for {
		fmt.Fprint(out, "> ")
		if !s.Scan() {
			return s.Err()
		}
		fields := strings.Fields(s.Text())
		if len(fields) == 0 {
			continue
		}
		for id, p := range active {
			select {
			case <-p.done:
				delete(active, id)
			default:
			}
		}
		if len(fields) == 1 && fields[0] == "quit" {
			return nil
		}
		if len(fields) == 1 && fields[0] == "list" {
			for id, p := range allowed {
				_, ok := active[id]
				fmt.Fprintf(out, "%s | running: %t | %s\n", id, ok, p)
			}
			continue
		}
		if len(fields) != 2 {
			fmt.Fprintln(out, "Invalid command")
			continue
		}
		id := fields[1]
		p, ok := allowed[id]
		if !ok {
			fmt.Fprintln(out, "Not in local allowlist")
			continue
		}
		switch fields[0] {
		case "open":
			if _, ok = active[id]; ok {
				fmt.Fprintln(out, "Already started")
				continue
			}
			info, e := os.Stat(p)
			if e != nil || !info.Mode().IsRegular() {
				fmt.Fprintln(out, "Not a regular executable")
				continue
			}
			fmt.Fprintf(out, "Start %s locally? Type YES: ", p)
			if !s.Scan() || s.Text() != "YES" {
				continue
			}
			cmd := exec.Command(p)
			cmd.Dir = filepath.Dir(p)
			if e = cmd.Start(); e != nil {
				fmt.Fprintln(out, e)
				continue
			}
			done := make(chan struct{})
			active[id] = running{cmd, done}
			go func() { _ = cmd.Wait(); close(done) }()
			fmt.Fprintln(out, "Started", id)
		case "close":
			proc, ok := active[id]
			if !ok {
				fmt.Fprintln(out, "Not started in this session; close it in the OS")
				continue
			}
			fmt.Fprintf(out, "Force close %s? Unsaved work may be lost. Type YES: ", id)
			if !s.Scan() || s.Text() != "YES" {
				continue
			}
			select {
			case <-proc.done:
				delete(active, id)
				fmt.Fprintln(out, "Already stopped")
			default:
				if e := proc.cmd.Process.Kill(); e != nil {
					fmt.Fprintln(out, e)
				} else {
					<-proc.done
					delete(active, id)
					fmt.Fprintln(out, "Stopped", id)
				}
			}
		default:
			fmt.Fprintln(out, "Unknown command")
		}
	}
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
