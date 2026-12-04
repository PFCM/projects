// binary projects manages projects.
package main

import (
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/fatih/color"
)

var (
	dirFlag = flag.String("dir", ".", "`path` to project directory")
)

func main() {
	flag.Parse()

	if flag.NArg() == 0 {
		fatalf("no command specified\n")
	}
	switch cmd := flag.Arg(0); cmd {
	case "init":
		if err := initProject(*dirFlag); err != nil {
			fatalf("%v\n", err)
		}
	case "overview":
		if err := overview(*dirFlag); err != nil {
			fatalf("%v\n", err)
		}
	case "task":
		if err := task(*dirFlag); err != nil {
			fatalf("%v\n", err)
		}
	default:
		fatalf("unknown command %q\n", cmd)
	}
}

func fatalf(msg string, args ...any) {
	fmt.Fprintf(os.Stderr, msg, args...)
	os.Exit(1)
}

//go:embed prd.md
var prdContents []byte

//go:embed design.md
var designContents []byte

func initProject(dir string) error {
	if err := os.MkdirAll(filepath.Join(dir, "tasks"), 0755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "reviews"), 0755); err != nil {
		return err
	}
	if err := maybeWrite(filepath.Join(dir, "prd.md"), prdContents); err != nil {
		return err
	}
	return maybeWrite(filepath.Join(dir, "design.md"), designContents)
}

func maybeWrite(path string, contents []byte) error {
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			fmt.Fprintf(os.Stderr, "%s: already exists, skipping", path)
			return nil
		}
		return err
	}
	return os.WriteFile(path, contents, 0755)
}

func overview(dir string) error {
	tasks, err := readTasks(dir)
	if err != nil {
		return err
	}

	var (
		byID   = make(map[string]Task, len(tasks))
		blocks = make(map[string][]string) // id -> ids of tasks it blocks
		roots  []string                    // tasks with no blockers
	)
	for _, t := range tasks {
		byID[t.ID] = t
		for _, b := range t.BlockedBy {
			blocks[b] = append(blocks[b], t.ID)
		}
		if len(t.BlockedBy) == 0 {
			roots = append(roots, t.ID)
		}
	}
	slices.SortFunc(roots, compareIDs)

	for _, root := range roots {
		writeTasksFrom(os.Stdout, root, byID, blocks)
	}
	return nil
}

func writeTasksFrom(w io.Writer, root string, tasks map[string]Task, blocks map[string][]string) {
	blocked := func(t Task) bool {
		if t.Status != TaskStatusTODO {
			return false
		}
		for _, pid := range t.BlockedBy {
			if tasks[pid].Status != TaskStatusDone {
				return true
			}
		}
		return false
	}

	printTaskID := func(t Task) {
		var c *color.Color
		switch t.Status {
		case TaskStatusDone:
			c = color.New(color.FgGreen, color.Bold)
		case TaskStatusInProgress:
			c = color.New(color.FgBlue, color.Bold)
		case TaskStatusInReview:
			c = color.New(color.FgCyan, color.Bold)
		case TaskStatusTODO:
			if blocked(t) {
				c = color.New(color.FgRed, color.Bold)
			} else {
				c = color.New(color.FgYellow, color.Bold)
			}
		default:
			c = color.New()
		}
		c.Fprint(w, t.ID)
	}

	type frame struct {
		id     string
		line   string
		indent string
	}
	var (
		todo = []frame{{id: root}}
		seen = make(map[string]bool)
	)
	for len(todo) > 0 {
		cur := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		fmt.Fprint(w, cur.line)
		if seen[cur.id] {
			printTaskID(tasks[cur.id])
			fmt.Fprintln(w)
			continue
		}
		seen[cur.id] = true
		t := tasks[cur.id]
		status := " - " + t.Status.String()
		if t.Status == TaskStatusTODO {
			status = ""
		}
		if t.Claim != (Claim{}) {
			status = fmt.Sprintf(" [%s %s]", t.Claim.By, t.Claim.At.Local().Format("2006-01-02 15:04"))
		}
		printTaskID(t)
		fmt.Fprintf(w, ": %s%s\n", t.Title, status)
		// Backwards, because they're pushed to a stack and popped in reverse.
		children := blocks[cur.id]
		slices.SortFunc(children, func(a, b string) int {
			return -compareIDs(a, b)
		})
		for i, child := range children {
			branch, indent := "├── ", "│   "
			if i == 0 {
				branch, indent = "└── ", "    "
			}
			todo = append(todo, frame{
				id:     child,
				line:   cur.indent + branch,
				indent: cur.indent + indent,
			})
		}
	}
}

func compareIDs(a, b string) int {
	ap, an := splitID(a)
	bp, bn := splitID(b)
	if c := strings.Compare(ap, bp); c != 0 {
		return c
	}
	return an - bn
}

func splitID(id string) (string, int) {
	// TODO: big assumption that isn't super clearly documented
	i := strings.IndexFunc(id, unicode.IsDigit)
	if i < 0 {
		return id, 0
	}
	n, err := strconv.Atoi(id[i:])
	if err != nil {
		panic(err)
	}
	return id[:i], n
}
