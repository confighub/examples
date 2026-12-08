package argo

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The jq that live_tokens hands to cub keeps a token that has neither been
// revoked nor expired. cub evaluates it; jq, where it is installed, evaluates
// it the same way.
func TestLiveTokensFilterDropsRevokedAndExpiredTokens(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("no jq")
	}
	expr := regexp.MustCompile(`token list "\$1" -o jq='([^']+)'`).FindStringSubmatch(strings.Join(credentialHelpers(), "\n"))
	if expr == nil {
		t.Fatal("live_tokens hands cub no jq expression")
	}
	tokens := `[
	  {"UserToken": {"Jti": "live", "Description": "Argo CD, argo estate", "RevokedAt": null, "ExpiresAt": null}},
	  {"UserToken": {"Jti": "revoked", "Description": "Argo CD, argo estate", "RevokedAt": "2026-10-26T10:00:00Z", "ExpiresAt": null}},
	  {"UserToken": {"Jti": "expired", "Description": "Argo CD, argo estate", "RevokedAt": null, "ExpiresAt": "2020-01-01T00:00:00.123Z"}},
	  {"UserToken": {"Jti": "later", "Description": "Argo CD, argo estate", "RevokedAt": null, "ExpiresAt": "2999-01-01T00:00:00.5Z"}}
	]`
	cmd := exec.Command("jq", "-r", expr[1])
	cmd.Stdin = strings.NewReader(tokens)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got := string(out); got != "live Argo CD, argo estate\nlater Argo CD, argo estate\n" {
		t.Errorf("live tokens:\n%s", got)
	}
}

// A repo-creds Secret whose token ConfigHub lists as live keeps it: no new
// token, and only the estate's other tokens are revoked.
func TestArgoHandoverKeepsALiveToken(t *testing.T) {
	r := runArgoHandover(t, "ARGOCD_CONTEXT=ctx-a", "HELD_JTI=j-held", "LIVE_JTIS=j-held j-old")
	if r.err != nil {
		t.Fatalf("%v\n%s", r.err, r.out)
	}
	if strings.Contains(r.log, "token create") {
		t.Errorf("a live token is kept, not replaced:\n%s", r.log)
	}
	if !strings.Contains(r.log, "confighub.com/token-jti=j-held") {
		t.Errorf("the Secret records the token it holds:\n%s", r.log)
	}
	if !strings.Contains(r.log, "token revoke argo-delivery j-old --quiet") || strings.Contains(r.log, "revoke argo-delivery j-held") || strings.Contains(r.log, "j-other") {
		t.Errorf("only the estate's other tokens are revoked:\n%s", r.log)
	}
	checkSecretsWithoutApply(t, r.log, "s3cr3t")
}

// A Secret from an earlier version records no token: a new one is issued, and
// the tokens earlier runs issued for the estate are revoked.
func TestArgoHandoverReplacesATokenItCannotFind(t *testing.T) {
	r := runArgoHandover(t, "ARGOCD_CONTEXT=ctx-a", "LIVE_JTIS=j-one j-two")
	if r.err != nil {
		t.Fatalf("%v\n%s", r.err, r.out)
	}
	if !strings.Contains(r.log, "token create argo-delivery --description Argo CD, argo estate") {
		t.Errorf("a new token is issued:\n%s", r.log)
	}
	if !strings.Contains(r.log, "confighub.com/token-jti=jti-new") {
		t.Errorf("the Secret records the new token:\n%s", r.log)
	}
	for _, old := range []string{"j-one", "j-two"} {
		if !strings.Contains(r.log, "token revoke argo-delivery "+old+" --quiet") {
			t.Errorf("%s is revoked:\n%s", old, r.log)
		}
	}
	if strings.Contains(r.log, "revoke argo-delivery jti-new") {
		t.Errorf("the new token is not revoked:\n%s", r.log)
	}
	checkSecretsWithoutApply(t, r.log, "s3cr3t")
}

// checkSecretsWithoutApply: no Secret goes through kubectl apply, and the
// token is on no command line.
func checkSecretsWithoutApply(t *testing.T, log, token string) {
	t.Helper()
	for _, l := range strings.Split(log, "\n") {
		if strings.Contains(l, "apply -f -") && strings.Contains(strings.ToLower(l), "secret") {
			t.Errorf("a Secret is applied: %s", l)
		}
		if strings.Contains(l, token) {
			t.Errorf("the token is on a command line: %s", l)
		}
	}
	if !strings.Contains(log, "replace -f -") && !strings.Contains(log, "create -f -") {
		t.Errorf("no Secret is written with create or replace:\n%s", log)
	}
}

const k8sbotStubKubectl = `#!/usr/bin/env bash
echo "kubectl $*" >> "$STUB_LOG"
case " $* " in
  *" get secret k8sbot-secrets "*"key-id"*) echo "${HELD_KID:-}" ;;
  *" get secret k8sbot-secrets "*"CONFIGHUB_AUTH_PRIVATE_KEY"*) printf '{"d":"old-private"}' | base64 ;;
  *" -n k8sbot get deployment k8sbot "*"CONFIGHUB_CHANNEL"*) echo "${K8SBOT_CHANNEL:-}" ;;
  *" -n argobot get deployment argobot "*"CONFIGHUB_CHANNEL"*) echo "${ARGOBOT_CHANNEL:-}" ;;
  *" --local "*) cat ;;
  *" replace -f - "*|*" create -f - "*) cat > "$STUB_LOG.secret" ;;
  *" apply -k "*) cat "${@: -1}/kustomization.yaml" > "${KUSTOMIZATION_OUT:-$STUB_LOG.kustomization}" ;;
  *" create secret generic "*)
    for a in "$@"; do case "$a" in --from-file=*) echo "# key: $(cat "${a#--from-file=*=}")" >> "$STUB_LOG" ;; esac; done ;;
esac
exit 0
`

const k8sbotStubCub = `#!/usr/bin/env bash
echo "cub $*" >> "$STUB_LOG"
case " $* " in
  *" target list "*) echo dev-1 ;;
  *" channel get argo-targets/argobot "*) [ -n "${OLD_CHANNEL:-}" ] || exit 1 ;;
  *" channel get argo-targets/k8sbot "*) [ -n "${NEW_CHANNEL:-}" ] || exit 1 ;;
  *" key list "*)
    for k in ${KEYS:-}; do echo "$k k8sbot on ctx-a"; done
    for k in ${ARGOBOT_KEYS:-}; do echo "$k argobot on ctx-a"; done
    echo "k-other fluxbot on dev"
    [ ! -f "$STUB_LOG.added" ] || echo "k-new k8sbot on ctx-a" ;;
  *" key add "*)
    set -- $*; while [ "$1" != --generate ]; do shift; done
    printf '{"d":"new-private"}' > "$2"; touch "$STUB_LOG.added" ;;
esac
exit 0
`

func runK8sbot(t *testing.T, env ...string) (out, log string, err error) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "k8sbot.sh")
	if err := os.WriteFile(script, []byte(K8sbotScript("argo")), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	for name, body := range map[string]string{"kubectl": k8sbotStubKubectl, "cub": k8sbotStubCub} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	calls := filepath.Join(t.TempDir(), "calls.log")
	cmd := exec.Command("bash", script)
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"STUB_LOG="+calls, "ARGOCD_CONTEXT=ctx-a", "CONFIGHUB_URL=https://hub.example")
	cmd.Env = append(cmd.Env, env...)
	b, err := cmd.CombinedOutput()
	l, _ := os.ReadFile(calls)
	return string(b), string(l), err
}

func mustRunK8sbot(t *testing.T, env ...string) (out, log string) {
	t.Helper()
	out, log, err := runK8sbot(t, env...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return out, log
}

// A key ConfigHub still lists is kept: the Secret is rewritten with it, which
// drops a copy an earlier kubectl apply left, and nothing restarts.
func TestK8sbotKeepsARegisteredKey(t *testing.T) {
	_, log := mustRunK8sbot(t, "HELD_KID=k-held", "KEYS=k-held k-old")
	if strings.Contains(log, "key add") || strings.Contains(log, "rollout restart") {
		t.Errorf("a registered key is kept:\n%s", log)
	}
	if !strings.Contains(log, `# key: {"d":"old-private"}`) || !strings.Contains(log, "confighub.com/key-id=k-held") {
		t.Errorf("the Secret is written with the key it held:\n%s", log)
	}
	if !strings.Contains(log, "key delete argo-delivery k-old") || strings.Contains(log, "delete argo-delivery k-held") || strings.Contains(log, "k-other") {
		t.Errorf("only k8sbot's other keys are removed:\n%s", log)
	}
	checkKeyOffCommandLines(t, log)
}

// A key ConfigHub no longer lists, after the account was deleted and made
// again say, or a Secret from an earlier version that records none, is
// replaced, and k8sbot restarts to read it.
func TestK8sbotReplacesAKeyConfigHubDoesNotList(t *testing.T) {
	for _, held := range []string{"HELD_KID=k-gone", "HELD_KID="} {
		_, log := mustRunK8sbot(t, held, "KEYS=k-old")
		if !strings.Contains(log, `key add argo-delivery --generate`) || !strings.Contains(log, `# key: {"d":"new-private"}`) {
			t.Errorf("%s: a new key goes in the Secret:\n%s", held, log)
		}
		if !strings.Contains(log, "confighub.com/key-id=k-new") || !strings.Contains(log, "key delete argo-delivery k-old") || strings.Contains(log, "delete argo-delivery k-new") || strings.Contains(log, "k-other") {
			t.Errorf("%s: the Secret records the new key, and only k8sbot's earlier keys are removed:\n%s", held, log)
		}
		if !strings.Contains(log, "rollout restart deployment/k8sbot") {
			t.Errorf("%s: k8sbot restarts to read the new key:\n%s", held, log)
		}
		if strings.Contains(log, "apply -f - ") {
			t.Errorf("%s: no Secret is applied:\n%s", held, log)
		}
		checkKeyOffCommandLines(t, log)
	}
}

// k8sbot is installed from its own release, listens on this estate's Channel,
// and stores no cluster facts. The settings go into the Deployment before it
// is applied, so a run applies it once, and one that changes nothing leaves
// k8sbot running.
func TestK8sbotRunsK8sbotOnTheEstatesChannel(t *testing.T) {
	_, log := mustRunK8sbot(t)
	if !strings.Contains(log, "cub channel create k8sbot --space argo-targets") {
		t.Errorf("the Channel is made:\n%s", log)
	}
	if strings.Contains(log, "set env") || strings.Contains(log, "set image") || strings.Contains(log, "apply -f https://") {
		t.Errorf("the Deployment is applied once, with its settings in it:\n%s", log)
	}
	if strings.Contains(log, "delete namespace argobot") || strings.Contains(log, "channel delete") {
		t.Errorf("with no argobot, nothing of argobot's is deleted:\n%s", log)
	}
	// Run again, the Channel exists: it is granted again, not made again.
	_, log = mustRunK8sbot(t, "NEW_CHANNEL=1")
	if !strings.Contains(log, "cub channel update argo-targets/k8sbot --patch --permission Claim:serviceaccount:argo-delivery") || strings.Contains(log, "channel create") {
		t.Errorf("an existing Channel is updated:\n%s", log)
	}
}

// The kustomization k8sbot.sh applies renders, with kubectl's own kustomize,
// to k8sbot's Deployment with this estate's settings, its pinned image, and no
// CONFIGHUB_TARGET. k8sbot's manifest is stood in for by a local copy of what
// the patch touches: its placeholders.
func TestK8sbotKustomizationRenders(t *testing.T) {
	if _, err := exec.LookPath("kubectl"); err != nil {
		t.Skip("no kubectl")
	}
	dir := t.TempDir()
	k := filepath.Join(dir, "kustomization.yaml")
	if out, _, err := runK8sbot(t, "KUSTOMIZATION_OUT="+k, "ARGOCD_NAMESPACE=argocd"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	body, err := os.ReadFile(k)
	if err != nil {
		t.Fatal(err)
	}
	url := "https://raw.githubusercontent.com/confighub/k8sbot/" + K8sbotVersion + "/manifests/k8sbot.yaml"
	if !strings.Contains(string(body), "- "+url+"\n") {
		t.Fatalf("the manifest comes from k8sbot's release:\n%s", body)
	}
	manifest := `apiVersion: apps/v1
kind: Deployment
metadata: {name: k8sbot, namespace: k8sbot}
spec:
  selector: {matchLabels: {app: k8sbot}}
  template:
    metadata: {labels: {app: k8sbot}}
    spec:
      containers:
      - name: k8sbot
        image: ghcr.io/confighub/k8sbot:v0.0.1
        env:
        - {name: CONFIGHUB_URL, value: "https://hub.confighub.com"}
        - name: CONFIGHUB_AUTH_PRIVATE_KEY
          valueFrom: {secretKeyRef: {name: k8sbot-secrets, key: CONFIGHUB_AUTH_PRIVATE_KEY}}
        - {name: ARGO_NAMESPACE, value: "argocd"}
        - {name: CONFIGHUB_CHANNEL, value: confighubplaceholder}
        - {name: CONFIGHUB_TARGET, value: confighubplaceholder}
`
	if err := os.WriteFile(filepath.Join(dir, "k8sbot.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(k, []byte(strings.Replace(string(body), url, "k8sbot.yaml", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("kubectl", "kustomize", dir).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got := string(out)
	for _, want := range []string{
		"image: ghcr.io/confighub/k8sbot:" + K8sbotVersion,
		"name: CONFIGHUB_URL\n          value: https://hub.example",
		"name: CONFIGHUB_CHANNEL\n          value: argo-targets/k8sbot",
		"name: ARGO_NAMESPACE\n          value: argocd",
		"secretKeyRef:",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "CONFIGHUB_TARGET") || strings.Contains(got, "confighubplaceholder") {
		t.Errorf("no placeholder is left:\n%s", got)
	}
}

// The argobot an earlier cub argo installed for these Targets goes once k8sbot
// runs: its Namespace, its RBAC outside that Namespace, its Channel and its
// keys.
func TestK8sbotReplacesThisEstatesArgobot(t *testing.T) {
	out, log := mustRunK8sbot(t, "ARGOBOT_CHANNEL=argo-targets/argobot", "OLD_CHANNEL=1", "ARGOBOT_KEYS=a-one a-two")
	rollout := strings.Index(log, "rollout status deployment/k8sbot")
	gone := strings.Index(log, "delete namespace argobot")
	if rollout < 0 || gone < rollout {
		t.Errorf("argobot goes only after k8sbot has rolled out:\n%s", log)
	}
	for _, want := range []string{
		"-n argocd delete role,rolebinding argobot-argocd --ignore-not-found",
		"delete clusterrole,clusterrolebinding argobot-read --ignore-not-found",
		"cub channel delete argo-targets/argobot --quiet",
		"key delete argo-delivery a-one",
		"key delete argo-delivery a-two",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("want %q:\n%s", want, log)
		}
	}
	if !strings.Contains(out, "removed argobot, which k8sbot replaces") {
		t.Errorf("it says so:\n%s", out)
	}
}

// An argobot listening on another Channel is not this estate's: it stays, and
// so do its Channel and keys.
func TestK8sbotLeavesAnotherArgobot(t *testing.T) {
	out, log := mustRunK8sbot(t, "ARGOBOT_CHANNEL=cluster-dev/argobot", "OLD_CHANNEL=1", "ARGOBOT_KEYS=a-one")
	if strings.Contains(log, "delete namespace argobot") || strings.Contains(log, "argobot-read") || strings.Contains(log, "channel delete") || strings.Contains(log, "a-one") {
		t.Errorf("another argobot is left alone:\n%s", log)
	}
	if !strings.Contains(out, "it is not this estate's, so it stays") {
		t.Errorf("it says why:\n%s", out)
	}
}

// A k8sbot already listening on another Channel, as `cub cluster attach`
// installs ConfigHub's own, is not taken over: the script stops before it
// changes anything.
func TestK8sbotWillNotTakeOverAnotherK8sbot(t *testing.T) {
	out, log, err := runK8sbot(t, "K8SBOT_CHANNEL=cluster-dev/k8sbot")
	if err == nil {
		t.Fatalf("it should stop:\n%s", out)
	}
	if !strings.Contains(out, "not this estate's, and nothing was changed") {
		t.Errorf("it says why:\n%s", out)
	}
	for _, l := range strings.Split(log, "\n") {
		if strings.Contains(l, " apply ") || strings.Contains(l, "cub serviceaccount") || strings.Contains(l, "cub target update") || strings.Contains(l, "cub channel") {
			t.Errorf("nothing is changed: %s", l)
		}
	}
}

// checkKeyOffCommandLines: the private half reaches the Secret through a file
// descriptor, on no kubectl or cub command line.
func checkKeyOffCommandLines(t *testing.T, log string) {
	t.Helper()
	for _, l := range strings.Split(log, "\n") {
		if (strings.HasPrefix(l, "kubectl ") || strings.HasPrefix(l, "cub ")) && strings.Contains(l, "private") {
			t.Errorf("the key is on a command line: %s", l)
		}
	}
}

// Run again on an estate an earlier version handed over, handover.sh moves
// nothing, and replaces that version's credential: the way 0.4.0's applied,
// never-revoked tokens are cleaned up.
func TestArgoHandoverRunAgainReplacesTheCredentialAndMovesNothing(t *testing.T) {
	r := runArgoHandover(t, "ARGOCD_CONTEXT=ctx-a", "APPS_READ_OCI=1", "LIVE_JTIS=j-one j-two")
	if r.err != nil {
		t.Fatalf("%v\n%s", r.err, r.out)
	}
	if !strings.Contains(r.out, "already reads ConfigHub") || strings.Contains(r.log, "patch application") {
		t.Errorf("an Application that reads ConfigHub is left as it is:\n%s\n%s", r.out, r.log)
	}
	if !strings.Contains(r.log, "confighub.com/token-jti=jti-new") || !strings.Contains(r.log, "token revoke argo-delivery j-one --quiet") || !strings.Contains(r.log, "token revoke argo-delivery j-two --quiet") {
		t.Errorf("the credential is replaced and the earlier tokens revoked:\n%s", r.log)
	}
	checkSecretsWithoutApply(t, r.log, "s3cr3t")
}
