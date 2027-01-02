// Command release-notes prints grouped release notes for a git commit range.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/prulloac/kumonosu/release"
)

func main() {
	from := flag.String("from", "", "exclusive start revision (previous tag)")
	to := flag.String("to", "HEAD", "inclusive end revision")
	flag.Parse()
	rangeSpec := *to
	if strings.TrimSpace(*from) != "" {
		rangeSpec = *from + ".." + *to
	}
	command := exec.Command("git", "log", "--pretty=format:%s", rangeSpec)
	output, err := command.Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, "release-notes: git log failed:", err)
		os.Exit(1)
	}
	fmt.Print(release.GroupReleaseNotes(strings.Split(strings.TrimSpace(string(output)), "\n")))
}
