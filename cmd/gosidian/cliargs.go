package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gosidian/gosidian/internal/config"
	"github.com/gosidian/gosidian/internal/statedir"
)

// envOverride sets *target to the env var's value when the current value of
// target is still the default (i.e. the user didn't pass the corresponding
// CLI flag). This keeps the POSIX precedence CLI > env > default.
func envOverride(target *string, envName, defaultVal string) {
	if target == nil || *target != defaultVal {
		return
	}
	if v := config.Env(envName); v != "" {
		*target = v
	}
}

// stateFlags gives a CLI subcommand the two options that say where its files
// are; cliVaultDir and cliStateDir read them.
func stateFlags(fs *flag.FlagSet) (vaultDir, stateDir *string) {
	return fs.String("vault", "", "vault directory"),
		fs.String("state-dir", "", "state dir (default <vault>/.gosidian; env GOSIDIAN_STATE_DIR)")
}

// cliVaultDir returns the vault of a CLI subcommand: --vault, or else
// GOSIDIAN_VAULT, as for `serve`. Inside the container the variable is set
// and the subcommands used to demand the flag anyway (IMP-112).
func cliVaultDir(flagVal string) string {
	envOverride(&flagVal, "GOSIDIAN_VAULT", "")
	if flagVal == "" {
		log.Fatal("--vault (or GOSIDIAN_VAULT) is required")
	}
	return flagVal
}

// cliStateDir resolves the state dir like `serve` does (ADR-023):
// --state-dir > GOSIDIAN_STATE_DIR > <vault>/.gosidian.
func cliStateDir(vaultDir, stateDirFlag string) string {
	abs, err := filepath.Abs(cliVaultDir(vaultDir))
	if err != nil {
		log.Fatalf("vault: %v", err)
	}
	sdir, _, err := statedir.Resolve(abs, stateDirFlag, os.Getenv(statedir.EnvVar))
	if err != nil {
		log.Fatalf("state dir: %v", err)
	}
	return sdir
}

// usageError ends the process for a command line gosidian does not
// understand: why on standard error, and exit code 2, as the flag package
// does for an option it does not know.
func usageError(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "gosidian: "+format+"\n", a...)
	os.Exit(2)
}

// anyArgs is what parseArgs takes for a command with no limit of arguments.
const anyArgs = -1

// parseArgs parses fs from args and returns the positional arguments, at
// most takes of them, wherever they sit among the flags. The flag package
// stops at the first one (secret set name --vault /vault) and leaves the
// options after it unread: a value with a space, unquoted, made a token for
// one project an administrator's. So one more than takes ends the command
// before it does anything.
func parseArgs(fs *flag.FlagSet, args []string, takes int) []string {
	_ = fs.Parse(args)
	var pos []string
	for fs.NArg() > 0 {
		if len(pos) == takes {
			usageError("%s: unexpected argument %q: quote a value that has spaces, and give a switch its value as --switch=value", fs.Name(), fs.Arg(0))
		}
		pos = append(pos, fs.Arg(0))
		_ = fs.Parse(fs.Args()[1:])
	}
	return pos
}

// cliAction returns what args ask of command, one of its known actions, and
// the arguments of the action. For anything else it prints the usage and
// ends the process: with 0 when that is what args ask for, with 2 for no
// action or an unknown one.
func cliAction(command string, args []string, usage func(), known ...string) (action string, rest []string) {
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}
	action = args[0]
	if slices.Contains(known, action) {
		return action, args[1:]
	}
	if action == "-h" || action == "--help" || action == "help" {
		usage()
		os.Exit(0)
	}
	fmt.Fprintf(os.Stderr, "unknown %s action %q%s\n\n", command, action, meant(action, known))
	usage()
	os.Exit(2)
	return "", nil
}

// meant ends the refusal of word with the known word it is close to, or
// that it begins; "" when there is none.
func meant(word string, known []string) string {
	best, least := "", max(1, len(word)/3)+1
	for _, k := range known {
		d := editDistance(word, k)
		if len(word) >= 3 && strings.HasPrefix(k, word) {
			d = 1
		}
		if d < least {
			best, least = k, d
		}
	}
	if best == "" {
		return ""
	}
	return fmt.Sprintf(" (did you mean %q?)", best)
}

// editDistance counts the letters to add, drop, change or swap with the next
// one to turn a into b.
func editDistance(a, b string) int {
	// The last two rows of the table, of the prefixes of a by those of b.
	var before []int
	last := make([]int, len(b)+1)
	for j := range last {
		last[j] = j
	}
	for i := 1; i <= len(a); i++ {
		row := make([]int, len(b)+1)
		row[0] = i
		for j := 1; j <= len(b); j++ {
			change := last[j-1]
			if a[i-1] != b[j-1] {
				change++
			}
			row[j] = min(last[j]+1, row[j-1]+1, change)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				row[j] = min(row[j], before[j-2]+1)
			}
		}
		before, last = last, row
	}
	return last[len(b)]
}
