package main

import (
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

type helpEntry struct {
	purpose, synopsis string
	examples          [2]string
}

const examplePlan = "7e046cf875311fae863a242c6231f8cd"

var helpEntries = map[string]helpEntry{
	"help":          {"Show command help.", "[COMMAND [SUBCOMMAND]]", [2]string{"help plan", "help repo add"}},
	"version":       {"Print the installed Writ version.", "[--json]", [2]string{"version", "version --json"}},
	"login":         {"Sign in to a control plane.", "[URL] [options]", [2]string{"login https://writ.example.org", "login --device"}},
	"logout":        {"End a saved sign-in.", "[URL] [options]", [2]string{"logout", "logout https://writ.example.org"}},
	"whoami":        {"Show your identity, teams, and grants.", "[options]", [2]string{"whoami", "whoami --json"}},
	"plan":          {"Plan an OpenTofu stack on the control plane.", "[options]", [2]string{"plan", "plan --default-branch --env prod"}},
	"apply":         {"Apply a saved plan and follow the run.", "PLAN_ID [options]", [2]string{"apply --remote " + examplePlan, "apply --remote " + examplePlan + " --json"}},
	"show":          {"Read a masked plan, an apply run, or an apply request.", "ID [options] | --request KEY", [2]string{"show " + examplePlan, "show " + examplePlan + " --json"}},
	"approve":       {"Approve a teammate's plan or withdraw your approval.", "PLAN [options] | --pipeline", [2]string{"approve " + examplePlan, "approve " + examplePlan + " --withdraw"}},
	"reject":        {"End a plan and record why it should no longer apply.", "PLAN --reason TEXT [options]", [2]string{`reject ` + examplePlan + ` --reason "Keep the existing database"`, `reject ` + examplePlan + ` --reason "Replaced by the reviewed change" --json`}},
	"status":        {"Show stacks with pending plans, plans ready to apply, or drift.", "[options]", [2]string{"status", "status --env prod"}},
	"plans":         {"List saved plans and their status.", "[options]", [2]string{"plans --env prod", "plans --repo infra --mr 42"}},
	"runs":          {"List apply runs and their status.", "[options]", [2]string{"runs --env prod", "runs --env prod --stack app --limit 10"}},
	"audit":         {"Read the control plane's audit log.", "[options]", [2]string{"audit --changes", "audit --env prod --stack app"}},
	"repo":          {"Register repositories and find their stacks.", "add | list | show", [2]string{"repo list", "repo show infra"}},
	"repo add":      {"Register a repository and discover its stacks.", "NAME FORGE/PROJECT [options] | [NAME] DIRECTORY", [2]string{"repo add infra gitlab/acme/infra", "repo add ./infra --server dev"}},
	"repo list":     {"List the control plane's repositories.", "[options]", [2]string{"repo list", "repo list --json"}},
	"repo show":     {"Show the stacks found on a repository's default branch.", "NAME [options]", [2]string{"repo show infra", "repo show infra --json"}},
	"ci":            {"Print the CI configuration for a repository.", "gitlab | github", [2]string{"ci gitlab --repo infra", "ci github --repo infra"}},
	"ci gitlab":     {"Print a GitLab CI configuration.", "--repo NAME [options]", [2]string{"ci gitlab --repo infra", "ci gitlab --repo infra --envs prod,staging"}},
	"ci github":     {"Print a GitHub Actions workflow.", "--repo NAME [options]", [2]string{"ci github --repo infra", "ci github --repo infra --envs prod,staging"}},
	"ui":            {"Print the address of the control UI.", "[options]", [2]string{"ui", "ui --server dev"}},
	"state":         {"Adopt, migrate, move, or export a stack's state.", "adopt | migrate | move | pull", [2]string{`state adopt app --env prod --version 1 --reason "Adopt the imported state"`, `state pull app --env prod --reason "Inspect state after a failed run" --out app.tfstate`}},
	"state adopt":   {"Allow Writ to use a state version written outside Writ.", "STACK --env ENV (--version N | --serial N) --reason TEXT [options]", [2]string{`state adopt app --env prod --version 1 --reason "Adopt the imported state"`, `state adopt app --env prod --serial 12 --reason "Adopt the state written by OpenTofu"`}},
	"state migrate": {"Copy a stack's state from S3 to Writ's HTTP backend.", "STACK --env ENV --reason TEXT [options]", [2]string{`state migrate app --env prod --reason "Move state to Writ"`, `state migrate app --env prod --reason "Move state to Writ" --json`}},
	"state move":    {"Move state between stack names on Writ's HTTP backend.", "FROM TO --env ENV --reason TEXT [options]", [2]string{`state move infra/app platform/app --env prod --reason "Move app to the platform repository"`, `state move infra/app infra/service --env prod --reason "Rename the app directory" --json`}},
	"state pull":    {"Export a stack's state, including secrets.", "STACK --env ENV --reason TEXT [options]", [2]string{`state pull app --env prod --reason "Inspect a failed apply" --out app.tfstate`, `state pull app --env prod --reason "Inspect a failed apply"`}},
	"serve":         {"Run or check a Writ control plane.", "--config FILE [options] | --dev [options]", [2]string{"serve --dev", "serve --config writ.hcl --check"}},
	"import":        {"Generate import code or check an import plan.", "bulk | accept", [2]string{"import bulk selection.json", "import accept --imports writ.imports.json plan.bin"}},
	"import bulk":   {"Generate OpenTofu code for existing objects.", "SELECTION.json [options] | --type TYPE --id ID [options]", [2]string{"import bulk selection.json", "import bulk --type random_pet --id existing-pet --out pets.tf"}},
	"import accept": {"Check that a plan imports the expected objects without changing them.", "--imports FILE PLAN [options]", [2]string{"import accept --imports writ.imports.json plan.bin", "import accept --imports writ.imports.json plan.bin --json"}},
	"agent":         {"Set up Writ instructions for coding agents.", "init [options]", [2]string{"agent init", "agent init --print"}},
	"agent init":    {"Install the Writ skill and agent instructions.", "[options]", [2]string{"agent init", "agent init --print"}},
	"mcp":           {"Serve Writ tools over MCP on standard input and output.", "[options]", [2]string{"mcp", "mcp --dir ./infra"}},
}

const shortHelp = `Usage: writ [global options] COMMAND [options]

  writ login URL   Sign in to a control plane
  writ plan        Plan a stack
  writ show ID     Read a plan or run
  writ apply       Apply the latest default-branch plan
  writ status      See plans waiting to apply and drift

Run writ help for all commands or writ help COMMAND for examples.
`

func rootHelp(w io.Writer) {
	fmt.Fprint(w, "Plan and apply OpenTofu stacks.\n\nUsage: writ [global options] COMMAND [options]\n\ncommands:\n")
	for _, name := range slices.Sorted(maps.Keys(helpEntries)) {
		if !strings.Contains(name, " ") {
			fmt.Fprintf(w, "  %-10s %s\n", name, helpEntries[name].purpose)
		}
	}
	fmt.Fprint(w, "\nRun writ help COMMAND for flags and examples.\n")
}

var globalOptions = []string{"server", "env", "dir", "verbose", "debug"}
var commonOptions = []string{"stack", "default-branch", "yes", "json", "limit", "repo", "commit"}

func printHelp(w io.Writer, name string, pos []string, fs *flag.FlagSet) {
	if len(pos) > 0 {
		if sub := name + " " + pos[0]; helpEntries[sub].purpose != "" {
			name = sub
		}
	}
	h := helpEntries[name]
	fmt.Fprintf(w, "%s\n\nUsage: writ %s %s\n\nOptions:\n", h.purpose, name, h.synopsis)
	for _, name := range commonOptions {
		if f := fs.Lookup(name); f != nil {
			printOption(w, f)
		}
	}
	fs.VisitAll(func(f *flag.Flag) {
		if !slices.Contains(globalOptions, f.Name) && !slices.Contains(commonOptions, f.Name) {
			printOption(w, f)
		}
	})
	fmt.Fprint(w, "\nGlobal options:\n")
	for _, name := range globalOptions {
		printOption(w, fs.Lookup(name))
	}
	fmt.Fprint(w, "\nExamples:\n")
	for _, line := range h.examples {
		fmt.Fprintln(w, "  writ "+line)
	}
}

func printOption(w io.Writer, f *flag.Flag) {
	arg, desc := flag.UnquoteUsage(f)
	if arg != "" {
		arg = " " + strings.ToUpper(arg)
	}
	fmt.Fprintf(w, "  %-27s %s\n", "--"+f.Name+arg, desc)
}
