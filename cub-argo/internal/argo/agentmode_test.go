package argo

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// cub refuses these writes when CONFIGHUB_AGENT is set and the flag is
// missing (ConfigHub v0.11.31), and agents run these scripts. The list is
// cub's own: every command it marks with requireForAgents.
var agentRequired = map[string]string{
	"unit create": "--change-desc", "unit update": "--change-desc", "unit revert": "--change-desc",
	"unit set-guard": "--change-desc", "unit set-protection": "--change-desc",
	"variant create": "--change-desc", "variant upload": "--change-desc",
	"variant revert": "--change-desc", "variant demote": "--change-desc",
	"function set": "--change-desc", "draft create": "--change-desc",
	"k8s refresh": "--change-desc", "invocation invoke-set": "--change-desc",
	"serviceaccount token create": "--description", "serviceaccount key add": "--description",
	"trigger create": "--description", "changeset create": "--description",
	"changeorder create": "--description", "attribute create": "--description",
}

var cubCall = regexp.MustCompile(`\bcub ([a-z][a-z-]* [a-z][a-z-]*(?: [a-z][a-z-]*)?)`)

// missingAgentFlags returns each line of script that runs, or tells a person
// to run, a cub write without the flag an agent has to give it.
func missingAgentFlags(script string) []string {
	var bad []string
	for _, l := range strings.Split(script, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "#") {
			continue
		}
		for _, m := range cubCall.FindAllStringSubmatchIndex(l, -1) {
			words := l[m[2]:m[3]]
			flag, ok := agentRequired[words]
			if !ok {
				two := strings.Join(strings.Fields(words)[:2], " ")
				if flag, ok = agentRequired[two]; !ok {
					continue
				}
			}
			// The rest of this command: up to the next && or ; or |.
			rest := l[m[1]:]
			if i := strings.IndexAny(rest, ";|&"); i >= 0 {
				rest = rest[:i]
			}
			if strings.Contains(rest, "--help") || strings.Contains(rest, "--dry-run") {
				continue
			}
			if !strings.Contains(rest, flag+" ") && !strings.HasSuffix(strings.TrimRight(rest, `"' `), flag) {
				bad = append(bad, strings.TrimSpace(l))
			}
		}
	}
	return bad
}

func TestScriptsGiveTheDescriptionsAgentsMustGive(t *testing.T) {
	dirs, _ := filepath.Glob("../../../gitops/argo/*")
	if len(dirs) == 0 {
		t.Skip("examples not present")
	}
	scripts := map[string]string{"argobot.sh": ArgobotScript("argo")}
	for _, d := range dirs {
		if _, err := os.Stat(d); err != nil {
			continue
		}
		p := planOf(t, d, Options{RepoRoot: repoRoot(t)})
		n := filepath.Base(d)
		scripts[n+"/apply.sh"] = ApplyScript(p, "argo", ".")
		scripts[n+"/handover.sh"] = HandoverScript(p, "argo", ".")
		scripts[n+"/move.sh"] = MoveScript(p, "argo")
		scripts[n+"/cleanup.sh"] = CleanupScript(p, "argo")
	}
	for name, s := range scripts {
		for _, l := range missingAgentFlags(s) {
			t.Errorf("%s: %s", name, l)
		}
	}
}

func TestMissingAgentFlagsCatchesAWriteWithoutOne(t *testing.T) {
	bad := missingAgentFlags(`cub unit update --space s u f.yaml --quiet
echo "  cub unit update --space s u --empty && cub release publish s"
cub unit update --space s u f.yaml --change-desc 'ok' --quiet
case "$(cub variant create --help 2>&1)" in *x*) ;; esac
cub serviceaccount token create a --description "d" -o jq=.Token`)
	if len(bad) != 2 {
		t.Errorf("want the first two lines, got %q", bad)
	}
}
