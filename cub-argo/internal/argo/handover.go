package argo

import (
	"fmt"
	"path/filepath"
	"strings"
)

// HandoverScript writes the step that moves the estate: each layer's source is
// repointed at ConfigHub, top down, and nothing is deleted. Run it only after
// apply.sh, because a parent pointed at a Space that holds nothing is a parent
// syncing an empty source, and it prunes what it applied.
func HandoverScript(p *Plan, prefix, repoRel string) string {
	targets := prefix + "-targets"
	account := deliveryAccount(prefix)
	var L []string
	add := func(f string, a ...any) { L = append(L, fmt.Sprintf(f, a...)) }

	add("#!/usr/bin/env bash")
	add("# Move this Argo CD estate onto ConfigHub. Written by `cub argo apply`.")
	add("# Read it, then run it:")
	add("#")
	add("#   ARGOCD_CONTEXT=<kubectl context of the cluster Argo CD runs on> bash handover.sh")
	add("#")
	add("# with DEST_CONTEXT_<cluster>=<kubectl context> for each cluster Argo deploys")
	add("# to other than its own: step 0 names any that are missing.")
	add("#")
	add("# Run apply.sh first. Every step here is a patch, never a delete: the")
	add("# objects, their names and Argo's tracking of what they own all survive, so")
	add("# no workload is recreated. It goes top down, because a parent pointed at a")
	add("# Space that holds nothing prunes the children it applied.")
	add("#")
	add("# Rehearsed on Argo CD v3.5.3: a repoint preserved every UID, including the")
	add("# Pod's, with the rollout revision unchanged. Your estate is not that one.")
	add("# Read every step before running it, and start with one non-production")
	add("# estate.")
	add("set -euo pipefail")
	add(`cd "$(dirname "$0")"`)
	// The context is fixed once, here: a context switched in another terminal
	// mid-run would otherwise move the rest of the handover to another cluster.
	add(`ctx=${ARGOCD_CONTEXT:-$(kubectl config current-context 2>/dev/null || true)}`)
	add(`[ -n "$ctx" ] || { echo "no kubectl context: set ARGOCD_CONTEXT to the cluster Argo CD runs on"; exit 1; }`)
	add(`echo "every kubectl call below uses context $ctx"`)
	add(`k() { kubectl --context "$ctx" "$@"; }`)
	L = append(L, credentialHelpers()...)
	// show prints a kubectl command for a person to run later, naming the
	// context and namespace this run used rather than leaving them to whatever
	// is current when it is pasted.
	show := func(rest string) {
		// <gateway> is filled in once step 1 knows the address.
		add(`printf '  kubectl --context %%s -n %%s %%s\n' "$ctx" "$ns" "$(printf '%%s' %s | sed "s|<gateway>|${addr:-<gateway>}|")"`, q(rest))
	}
	add(`step() { printf '\n== %%s\n' "$*"; }`)
	add(`ns=${ARGOCD_NAMESPACE:-argocd}`)
	add("# The comparison before the template repoint renders from the repository.")
	if repoRel == "" {
		repoRel = "."
	}
	add("REPO_ROOT=${REPO_ROOT:-%s}", q(repoRel))
	if p.inflatesHelm() {
		// Rendered the way apply.sh rendered it; without the flag the
		// comparison fails on the chart before it compares anything.
		add(`KUSTOMIZE_FLAGS=${KUSTOMIZE_FLAGS:---enable-helm}`)
	}
	add("")

	add("# The state of this run: each parent's source as it was, recorded before it")
	add("# moves. If anything stops the script after a parent moved, the way back is")
	add("# printed; nothing is rolled back automatically.")
	add(`state=handover-state/argo.txt; mkdir -p handover-state; touch "$state"; moved=""; finished=0`)
	add("# While a parent still reads Git, what it reads now is its original, and it")
	add("# replaces any earlier record: a handover rolled back and started again may")
	add("# find its source changed. Once it reads the gateway, the record stands, for")
	add("# the way back from an interrupted run.")
	add("# The whole source is kept, not three fields of it: a repoint clears the")
	add("# kustomize, helm and directory settings a rendered release must not be")
	add("# built with, and the way back has to put them back too.")
	add(`record_source() {`)
	add(`  local was; was=$(k -n "$ns" get application "$1" -o jsonpath='{.spec.source}')`)
	add(`  case "$was" in *'"repoURL":"oci://'*) return 0 ;; esac`)
	add(`  grep -v -e "^$1	" -e "^$1|" "$state" > "$state.new" || true; mv "$state.new" "$state"`)
	add(`  printf '%%s\t%%s\n' "$1" "$was" >> "$state"`)
	add(`}`)
	add("# way_back: leaves first, then parents. Measured on Argo CD v3.5.3: moving")
	add("# root back alone puts everything back, every UID intact, but restores the Git")
	add("# AppProjects while a generated Application still reads the gateway, which is")
	add("# refused until it moves too. Undoing from the bottom avoids that.")
	add(`way_back() {`)
	add(`  local line name src url path rev`)
	add(`  [ -s handover-state/applications.txt ] && echo "  0. First the way back move-applications.sh prints, for each Application it made a Unit: restoring an ApplicationSet while its Applications are Units sets it and their parent against each other."`)
	add(`  echo "  1. Any ApplicationSet you retired (the 'Retire each ApplicationSet' step): if it is a Unit, restore that Unit to the revision before create-only and publish its Space; if it was applied by hand, set its spec.syncPolicy.applicationsSync back to what it was on the cluster. Either way the controller then puts its Applications back on the template's Git source."`)
	add(`  echo "  2. Any Application repointed through its Unit (an app of apps, or a child of one): put that Unit back as apply found it, from the copy apply wrote beside this script (run these from $PWD), and publish its Space:"`)
	for _, l := range p.unitWayBack(prefix) {
		add(`  echo %s`, q("       "+l))
	}
	add(`  echo "  3. Then each Application patched here, leaves before parents:"`)
	add(`  local lines=()`)
	add("  # A record is <name><tab><source JSON>. One written by an earlier version")
	add("  # of this script, <name>|<url>|<path>|<revision>, is read too: a handover")
	add("  # can outlive a plugin upgrade, and its way back must not.")
	add(`  while IFS= read -r line; do`)
	add(`    case "$line" in`)
	add(`      *"	"*) name=${line%%%%	*}; src=${line#*	} ;;`)
	add(`      *"|"*) IFS='|' read -r name url path rev <<< "$line"; src="{\"repoURL\":\"$url\",\"path\":\"$path\",\"targetRevision\":\"$rev\"}" ;;`)
	add(`      *) continue ;;`)
	add(`    esac`)
	add(`    case " $moved " in *" $name "*) ;; *) [ "${1:-}" = all ] || continue ;; esac`)
	add(`    src=${src//\'/\'\\\'\'}`)
	add(`    lines=("  kubectl --context '$ctx' -n '$ns' patch application $name --type merge -p '{\"spec\":{\"source\":$src}}'" "${lines[@]+"${lines[@]}"}")`)
	add(`  done < "$state"`)
	add(`  [ ${#lines[@]} -eq 0 ] || printf '%%s\n' "${lines[@]}"`)
	add(`}`)
	add(`stopped() {`)
	add(`  local rc=$?`)
	add(`  [ "$finished" = 1 ] && return`)
	add(`  [ -n "$moved" ] || { echo "Stopped (exit $rc) before any parent's source was changed." >&2; return; }`)
	add(`  echo >&2; echo "HANDOVER STOPPED (exit $rc) on context $ctx. These parents read ConfigHub:$moved" >&2`)
	add(`  echo "Nothing is rolled back automatically. The way back, leaves first:" >&2`)
	add(`  way_back >&2`)
	add(`  echo "Each parent's original source is in $state." >&2`)
	add(`}`)
	add(`trap stopped EXIT`)
	add("# repoint <application> <space> <what>: point it at its Space, and wait")
	add("# until Argo has read that Space's newest release. Only for an Application")
	add("# nothing above it syncs: one a parent syncs is changed in its Unit.")
	add(`repoint() {`)
	add(`  record_source "$1"`)
	add(`  if k -n "$ns" get application "$1" -o jsonpath='{.spec.source.repoURL}' | grep -q '^oci://'; then`)
	add(`    echo "$1 already reads ConfigHub"`)
	add(`  else`)
	add("    # The gateway serves one repository per Space, at /space/<space>. A")
	add("    # release is rendered already, so the tool settings that built it from")
	add("    # Git are cleared: kustomize or helm would try to build it again.")
	add(`    k -n "$ns" patch application "$1" --type merge -p "{\"spec\":{\"source\":{\"repoURL\":\"oci://${addr}/space/$2\",\"path\":\".\",\"targetRevision\":\"latest\",\"kustomize\":null,\"helm\":null,\"directory\":null,\"plugin\":null}}}"`)
	add(`  fi`)
	add(`  moved="$moved $1"`)
	add("  # Argo caches the digest it resolved for a tag, so a repoint alone can")
	add("  # leave it serving the release it read before. A hard refresh re-resolves")
	add("  # the tag, and is what argobot issues on every release.published.")
	add(`  k -n "$ns" annotate application "$1" argocd.argoproj.io/refresh=hard --overwrite`)
	add("  # Not --for=Synced. A parent reports OutOfSync while any child still")
	add("  # differs, and during a handover its children are exactly what is being")
	add("  # moved. What matters is that Argo could READ the new source.")
	add(`  local st="" want got=""`)
	add(`  for _ in $(seq 1 36); do`)
	add(`    st=$(k -n "$ns" get application "$1" -o jsonpath='{.status.sync.status}' 2>/dev/null)`)
	add(`    [ -n "$st" ] && [ "$st" != Unknown ] && break`)
	add(`    sleep 5`)
	add(`  done`)
	add(`  if [ "$st" = Unknown ] || [ -z "$st" ]; then`)
	add(`    echo "$1 could not read $2:" >&2`)
	add(`    k -n "$ns" get application "$1" -o jsonpath='{.status.conditions[*].message}' >&2; echo >&2`)
	add(`    return 1`)
	add(`  fi`)
	add("  # The digest Argo synced is the release it read: it has to be the one")
	add("  # ConfigHub holds as the newest, or a release went out unchecked. Argo")
	add("  # can still name the revision it synced before, so poll.")
	add(`  want=$(cub release get --space "$2" --oci-reference latest -o jq=.Release.ManifestDigest | tr -d '"')`)
	add(`  for _ in $(seq 1 36); do`)
	add(`    got=$(k -n "$ns" get application "$1" -o jsonpath='{.status.sync.revision}')`)
	add(`    [ "$got" = "$want" ] && break`)
	add(`    sleep 5`)
	add(`  done`)
	add(`  if [ "$got" != "$want" ]; then`)
	add(`    echo "  $1 synced ${got:-nothing it reports}, not $2's newest release $want" >&2; return 1`)
	add(`  fi`)
	add(`  echo "  $1 reads $2 at $got ($st; $3)"`)
	add(`}`)
	add("")
	// Steps: the check, the credential, one per parent, the proof, then one
	// for ApplicationSets and one for plain Applications where there are any.
	hasAppsets, hasApps := false, false
	for _, c := range p.Components {
		if len(c.Stages) == 0 {
			continue
		}
		if c.Kind == "ApplicationSet" {
			hasAppsets = true
		} else {
			hasApps = true
		}
	}
	total := 2 + len(p.controlSpaces(prefix))
	if hasAppsets {
		total++
	}
	if hasApps {
		total++
	}
	add(`step "0/%d Check before changing anything"`, total)
	// cub auth status, not a list call: a list goes through the entity API and
	// fails on a client/server version skew while the session is fine. See the
	// note in ApplyScript.
	add(`cub auth status >/dev/null 2>&1 || { echo "cub is not signed in to ConfigHub: run 'cub auth login', or 'cub auth login --private-key=<key>' on a server with no identity provider"; exit 1; }`)
	add(`image=$(k get deployment argocd-repo-server -n "$ns" -o jsonpath='{.spec.template.spec.containers[0].image}')`)
	add(`version=${image##*:}; version=${version#v}`)
	add(`if [ "$(printf '%%s\n' 3.1 "${version%%.*}.${version#*.}" | sort -V | head -1)" != 3.1 ]; then`)
	add(`  echo "Argo CD runs $version; an oci:// source is read natively from v3.1, so this handover is not available here"; exit 1`)
	add("fi")
	// The field comparison reads each Application's objects on the cluster it
	// deploys to. For every cluster other than Argo's own, that takes a context
	// this script cannot guess, so each is asked for by name up front.
	server := map[string]string{}
	for _, c := range p.Clusters {
		server[c.Name] = c.Server
	}
	var remote []string
	seenRemote := map[string]bool{}
	for _, c := range p.Components {
		if c.Kind != "ApplicationSet" {
			continue
		}
		for _, st := range c.Stages {
			for _, v := range st.Variants {
				if v.Path == "" || v.Path == "(multi-source)" || v.Cluster == "in-cluster" || seenRemote[v.Cluster] {
					continue
				}
				seenRemote[v.Cluster] = true
				remote = append(remote, v.Cluster)
			}
		}
	}
	if len(remote) > 0 {
		add("# Each Application's objects are read on the cluster it deploys to, so each")
		add("# cluster other than Argo CD's own needs its kubectl context:")
		add(`missing=""`)
		for _, cl := range remote {
			add(`[ -n "${%s:-}" ] || missing="$missing %s"`, destVar(cl), destVar(cl))
		}
		add(`[ -z "$missing" ] || { echo "set the kubectl context of each cluster Argo deploys to:$missing"; exit 1; }`)
	}

	// The projects gate every repoint, so they are checked before anything moves.
	var blocked []string
	for _, line := range p.Handover {
		if strings.HasPrefix(line, "first, add the gateway's oci:// address to sourceRepos") {
			blocked = append(blocked, line)
		}
	}
	if len(blocked) > 0 {
		add("# Until the gateway is allowed as a source, every repoint below is refused.")
		// Read from the cluster, not from the plan. The plan's reading comes
		// from the repository, so it cannot tell that the operator has already
		// widened sourceRepos -- and then this stops a handover that would have
		// worked, every time it is run.
		add(`still_blocked=""`)
		for _, name := range p.RestrictedProjects {
			add(`k -n "$ns" get appproject %s -o jsonpath='{.spec.sourceRepos}' 2>/dev/null | grep -q -e 'oci://' -e '"\*"' || still_blocked="$still_blocked %s"`, name, name)
		}
		add(`if [ -n "$still_blocked" ]; then`)
		add("echo %s", q(blocked[0]))
		// A Target does not record the gateway address, so the address is given here.
		add(`echo "  The address is oci://<gateway host>, the same CONFIGHUB_OCI this script takes:"`)
		add(`echo "    ConfigHub cloud:  oci://oci.hub.confighub.com"`)
		add(`echo "    self-hosted:      oci:// plus the host and port of confighub-oci-server,"`)
		add(`echo "                      as reachable FROM this cluster, not from your laptop."`)
		// Measured on Argo CD v3.5.3: these AppProjects are themselves synced by
		// the root Application with selfHeal on, so a kubectl patch of
		// sourceRepos is reverted within minutes and the repoint is refused
		// again with no sign of why. The change has to go where Argo reads it.
		add(`echo`)
		add(`echo "Change it in GIT, not with kubectl: these AppProjects are synced by an"`)
		add(`echo "Application with selfHeal on, so a patch here is undone within minutes."`)
		add(`echo "Commit the oci:// entry to the file that defines them, let Argo sync it,"`)
		add(`echo "then re-run this script. It re-reads the cluster and will carry on."`)
		add(`read -r -p "Press Return once sourceRepos allows it, or Ctrl-C to stop. " _ || true`)
		add("else")
		add(`  echo "sourceRepos already allows an oci:// source on every AppProject this needs."`)
		add("fi")
	}
	add("")

	add(`step "1/%d The credential Argo reads the gateway with"`, total)
	add("# A repository Secret for the gateway, holding a token of %s, the service", account)
	add("# account the Targets grant access to. The token goes from cub into the Secret")
	add("# through a variable and a heredoc, never to disk, the command line, or the")
	add("# terminal.")
	add(`addr=${CONFIGHUB_OCI:-}`)
	add("# The address is asked for as oci://<host>, and every use below writes the")
	add("# scheme itself, so take it off here: left on, each URL would carry it twice.")
	add(`addr=${addr#oci://}`)
	add(`if [ -z "$addr" ]; then`)
	add(`  echo "Set CONFIGHUB_OCI to the gateway address, oci://<gateway host>:"`)
	add(`  echo "  ConfigHub cloud:  oci://oci.hub.confighub.com"`)
	add(`  echo "  self-hosted:      oci:// plus the host and port of confighub-oci-server,"`)
	add(`  echo "                    as reachable FROM this cluster, not from your laptop."`)
	add(`  echo "then re-run with CONFIGHUB_OCI=<address> bash handover.sh"; exit 1`)
	add("fi")
	// repo-creds, not repository. Argo matches a "repository" Secret to an
	// Application by its url, and these repoURLs carry a /space/<space> path
	// that oci://<host> does not match -- so the credential was ignored, Argo
	// fell back to anonymous https, and it failed with "cannot get digest for
	// revision latest" over a scheme nobody asked for. repo-creds is the
	// prefix form. Measured on Argo CD v3.5.3.
	//
	// The prefix is this plan's Spaces, oci://<gateway>/space/<prefix>-, not
	// the whole gateway. Measured: two estates onboarded on one gateway each
	// wrote a repo-creds Secret for oci://<gateway>; Argo picked the stale
	// one, whose credential cleanup.sh had deleted, and the repointed root failed
	// with 401 Unauthorized. Argo takes the longest matching prefix, so a
	// credential scoped to its own Spaces is the one used for them.
	add("# The repository Secret's shape was verified against Argo CD v3.5.3:")
	add("#   type: oci, url with the oci:// scheme, a username and password. The")
	add("#   username is the word token and the password the token. The Application's")
	add("#   repoURL needs the scheme too — without it Argo treats the address as a git")
	add("#   repository and fails on \"list refs\".")
	add("# insecureOCIForceHttp is only for a gateway served over plain HTTP.")
	// The Secret is built with kubectl create secret generic, so every value,
	// insecureOCIForceHttp's "true" included, is a string, which is what Argo
	// reads. A heredoc would also put the token in a temporary file under
	// bash before 5.1, macOS's among them.
	add(`creds_url="oci://${addr}/space/%s-"`, prefix)
	add("# Another repo-creds Secret for this same prefix, or a longer one, would be")
	add("# the one Argo uses for these Spaces, and it holds another credential. A read")
	add("# that fails stops here: a check that cannot run has not passed.")
	add(`creds=$(k -n "$ns" get secrets -l argocd.argoproj.io/secret-type=repo-creds -o jsonpath='{range .items[*]}{.metadata.name}{" "}{.data.url}{"\n"}{end}') || { echo "could not read the repo-creds Secrets in $ns"; exit 1; }`)
	add(`while read -r other url64; do`)
	add(`  [ -n "$other" ] && [ "$other" != confighub-%s ] || continue`, targets)
	add(`  url=$(printf '%%s' "$url64" | base64 --decode 2>/dev/null) || url=""`)
	add(`  case "$url" in "$creds_url"*)`)
	add(`    echo "repo-creds Secret $other claims $url, so Argo would read these Spaces with its credential, not this one."`)
	add(`    echo "Remove it if it is left from an earlier onboarding: kubectl --context $ctx -n $ns delete secret $other"; exit 1 ;;`)
	add(`  esac`)
	add(`done <<< "$creds"`)
	add("# Argo CD reads the gateway with a token of %s. A token the Secret", account)
	add("# already holds is kept while ConfigHub lists it as live; otherwise a new")
	add("# one is issued, and the others issued for this estate are revoked once the")
	add("# Secret holds it. The token goes from cub into the Secret through variables")
	add("# and a file descriptor, never to disk or a command line.")
	add(`token_desc=%s`, q("Argo CD, "+prefix+" estate"))
	add(`held_jti=$(k -n "$ns" get secret confighub-%s -o jsonpath='{.metadata.annotations.confighub\.com/token-jti}' 2>/dev/null || true)`, targets)
	add(`token=""; jti=""`)
	add(`if [ -n "$held_jti" ] && live_tokens %s "$token_desc" | grep -xF "$held_jti" >/dev/null; then`, account)
	add(`  token=$(k -n "$ns" get secret confighub-%s -o jsonpath='{.data.password}' | base64 --decode)`, targets)
	add(`  jti=$held_jti`)
	add(`  echo "the repo-creds Secret's token of %s is live: kept"`, account)
	add("fi")
	add(`if [ -z "$token" ]; then`)
	add(`  issued=$(cub serviceaccount token create %s --description "$token_desc" -o jq='.UserToken.Jti + " " + .Token' | tr -d '"\n') || issued=""`, account)
	add(`  jti=${issued%%%% *}; token=${issued#* }`)
	add(`  [ -n "$jti" ] && [ -n "$token" ] && [ "$jti" != "$token" ] || { echo "could not issue a token for %s"; exit 1; }`, account)
	add("fi")
	add(`insecure=""; [ -z "${CONFIGHUB_OCI_PLAIN_HTTP:-}" ] || insecure=--from-literal=insecureOCIForceHttp=true`)
	add(`k -n "$ns" create secret generic confighub-%s --from-literal=type=oci --from-literal=url="$creds_url" --from-literal=username=token \`, targets)
	add(`  --from-file=password=<(printf '%%s' "$token") ${insecure:+"$insecure"} --dry-run=client -o yaml \`)
	add(`  | k label --local -f - argocd.argoproj.io/secret-type=repo-creds -o yaml \`)
	add(`  | k annotate --local -f - confighub.com/token-jti="$jti" -o yaml | write_secret "$ns" confighub-%s`, targets)
	add(`unset token issued`)
	add(`live_tokens %[1]s "$token_desc" | { while read -r old; do`, account)
	add(`  [ "$old" != "$jti" ] || continue`)
	add(`  cub serviceaccount token revoke %[1]s "$old" --quiet && echo "revoked an earlier token of %[1]s" || echo "could not revoke an earlier token of %[1]s: cub serviceaccount token revoke %[1]s $old"`, account)
	add(`done; } || echo "could not list the tokens of %s, so earlier ones are not revoked"`, account)
	add("")

	cs := p.controlSpaces(prefix)
	// Which control Space holds each parent as a Unit, once its own parent has
	// been repointed. A parent in this map is synced from ConfigHub by the time
	// its turn comes, so it cannot be patched on the cluster.
	ownedBy := map[string]string{}
	parentOf := map[string]string{}
	unitOf := map[string]string{}
	for _, outer := range cs {
		for _, f := range outer.Files {
			unit := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
			for _, inner := range cs {
				if inner.Parent == unit || strings.HasPrefix(unit, inner.Parent+"-") {
					ownedBy[inner.Parent] = outer.Space
					parentOf[inner.Parent] = outer.Parent
					// The Unit is named for the file, which is not always the
					// Application's own name: storefront lives in
					// storefront-app-of-apps.yaml.
					unitOf[inner.Parent] = unit
				}
			}
		}
	}
	step := 2
	for _, s := range cs {
		add(`step "%d/%d Repoint %s at %s"`, step, total, s.Parent, s.Space)
		add("# Its children are Units there by now, released to the argocd Target.")
		// A parent that is itself a child of an already-repointed parent is no
		// longer ours to patch: the grandparent syncs it from ConfigHub with
		// prune on, so a kubectl patch here is applied and then reverted on the
		// next reconcile -- measured, and it looks like it worked for about a
		// minute. The change has to be made to the Unit that defines it.
		if ownedBy[s.Parent] != "" {
			add(`echo "%s is a Unit in %s now, which %s syncs from ConfigHub."`, s.Parent, ownedBy[s.Parent], parentOf[s.Parent])
			add(`echo "Patching it here would be undone on the next reconcile. Change it where it"`)
			add(`echo "is defined, then let it flow down:"`)
			add(`echo "  cub unit data --space %s %s > %s.yaml"`, ownedBy[s.Parent], unitOf[s.Parent], unitOf[s.Parent])
			add(`echo "  # set spec.source.repoURL to oci://${addr}/space/%s, path '.', targetRevision latest"`, s.Space)
			add(`echo "  cub unit update --space %s %s %s.yaml --change-desc 'Read %s from ConfigHub'"`, ownedBy[s.Parent], unitOf[s.Parent], unitOf[s.Parent], s.Space)
			add(`echo "  cub release publish %s"`, ownedBy[s.Parent])
			add(`echo "That is a reviewed change, which is the point of it being a Unit."`)
			step++
			continue
		}
		// addr was resolved once in step 1, from CONFIGHUB_OCI or the Target.
		// Re-reading it here overwrote a good CONFIGHUB_OCI with the Target's
		// empty answer, and the repoint went in as oci:///space/<space> -- a
		// URL with no host, which Argo rejects as "not permitted in project"
		// rather than as malformed.
		add(`repoint %s %s %s`, q(s.Parent), q(s.Space), q("a parent reads OutOfSync until its children move too"))
		step++
	}

	// Every Application prunes, so what a Target holds has to match what the
	// overlay renders today before its source is moved to that Target.
	add(`step "%d/%d Prove nothing on the clusters would change"`, step, total)
	add("# Two questions, and only the second can see the cluster.")
	add("#")
	add("# Does what ConfigHub holds equal what the overlay renders today? That")
	add("# compares two things both derived from Git, so it catches Git moving")
	add("# since apply.sh, and nothing else.")
	add(`command -v kustomize >/dev/null || { echo "kustomize is not on PATH; this step re-renders with it"; exit 1; }`)
	add(`[ -d "$REPO_ROOT" ] || { echo "REPO_ROOT=$REPO_ROOT is not a directory: point it at the repository checkout"; exit 1; }`)
	add(`echo "  rendering with $(kustomize version)"`)
	add(`if ! git -C "$REPO_ROOT" diff --quiet 2>/dev/null; then`)
	add(`  echo "  note: $REPO_ROOT has uncommitted changes, so this renders something Argo is not applying" >&2`)
	add("fi")
	for _, l := range buildFunc {
		add("%s", l)
	}
	add("same() {")
	add("  local fresh got rc=0")
	add(`  fresh=$(mktemp); got=$(mktemp)`)
	add(`  build "$REPO_ROOT/$3" "${4:-}" > "$fresh" || { rm -f "$fresh" "$got"; return 1; }`)
	add(`  cub unit data --space "$1" "$2" > "$got" || { rm -f "$fresh" "$got"; return 1; }`)
	add(`  if diff -q <(grep -v '^\s*#' "$fresh") <(grep -v '^\s*#' "$got") >/dev/null; then`)
	add(`    echo "  $1 holds what $3 renders today"`)
	add("  else")
	add(`    echo "  $1 DIFFERS from what $3 renders today. Re-run apply.sh, then read the diff." >&2`)
	add(`    diff -u <(grep -v '^\s*#' "$fresh") <(grep -v '^\s*#' "$got") | head -40 >&2`)
	add("    rc=1")
	add("  fi")
	add(`  rm -f "$fresh" "$got"; return $rc`)
	add("}")
	add("")
	add("# And the one that matters: does what ConfigHub would deliver equal what")
	add("# Argo owns on the cluster right now? Argo's own status.resources is the")
	add("# record, so this sees objects that are on the cluster and not in Git at")
	add("# all. Where Argo prunes, those would be deleted the moment the source")
	add("# moves. No render-side check can see them.")
	// Every Application a variant stands for, generated or not: a check is
	// what licenses its repoint, whichever step makes it.
	for _, c := range p.Components {
		for _, st := range c.Stages {
			for _, v := range st.Variants {
				if v.Path == "" || v.Path == "(multi-source)" {
					continue
				}
				add("same %s %s %s%s", q(v.Space), q(c.Name), q(v.Path), v.recurseArg())
				dest := ""
				if v.Cluster != "in-cluster" {
					// The plan knows which Argo destination this cluster is, so
					// the context is bound to it rather than trusted by name.
					dest = fmt.Sprintf(` --destination-context "$%s" --destination %s`, destVar(v.Cluster), q(server[v.Cluster]))
				}
				// Bound to one release by digest, so the check says which bytes
				// it passed, and the repoint below can be compared with them.
				add(`%s=$(cub release get --space %s --oci-reference latest -o jq=.Release.ManifestDigest | tr -d '"')`, digestVar(v.Space), q(v.Space))
				add(`cub argo check --kube-context "$ctx" --fields --namespace "$ns" --application %s --space %s --unit %s --destination-namespace %s%s --release "$%s"`,
					q(v.Application), q(v.Space), q(c.Name), q(v.Namespace), dest, digestVar(v.Space))
			}
		}
	}
	add("")
	add("# What no controller claims on these namespaces, as a cross-check. This")
	add("# is cub-scout inferring ownership, not a gate: it finds what was applied")
	add("# by hand and would be left behind, which neither record above reports.")
	add("# cub-scout reads kubectl's current context and takes no flag for another,")
	add("# so each call gets a kubeconfig holding only the cluster it should read:")
	add("# otherwise it reports on whichever cluster happens to be current.")
	add(`scout() {`)
	add(`  local kc; kc=$(mktemp)`)
	add(`  if ! kubectl config view --minify --flatten --context "$1" > "$kc" 2>/dev/null; then`)
	add(`    rm -f "$kc"; echo "  no kubectl context $1; skipping the cross-check there" >&2; return 0`)
	add(`  fi`)
	add(`  KUBECONFIG="$kc" cub scout map list -q "$2" || true`)
	add(`  rm -f "$kc"`)
	add(`}`)
	add(`if command -v cub-scout >/dev/null || cub scout --help >/dev/null 2>&1; then`)
	seen := map[string]bool{}
	for _, c := range p.Components {
		for _, st := range c.Stages {
			for _, v := range st.Variants {
				key := v.Cluster + "/" + v.Namespace
				if v.Namespace == "" || seen[key] {
					continue
				}
				seen[key] = true
				on := `"$ctx"`
				if v.Cluster != "in-cluster" {
					on = `"${` + destVar(v.Cluster) + `:-}"`
				}
				// Kubernetes puts kube-root-ca.crt in every namespace, so it is
				// never something a handover leaves behind.
				add(`  scout %s %s`, on, q("owner=Native AND namespace="+v.Namespace+" AND name!=kube-root-ca.crt"))
			}
		}
	}
	add("else")
	add(`  echo "  cub-scout is not installed; skipping the unclaimed-resource cross-check"`)
	add("fi")
	add("")
	step++

	homes := p.unitHomes(prefix)
	if hasAppsets {
		add(`step "%d/%d Retire each ApplicationSet, then point its Applications at their Spaces"`, step, total)
		step++
		add("# An ApplicationSet generates one Application per cluster from ONE shared")
		add("# template, so it cannot give each cluster its own Space by editing that")
		add("# template with a literal. ConfigHub already holds the fleet enumerated --")
		add("# one variant Space per cluster, staged -- so the generator has nothing left")
		add("# to generate. It is retired, and each Application it made is pointed at its")
		add("# own Space: a literal address, one cluster at a time, which is what makes a")
		add("# staged rollout possible at all.")
		add("#")
		add("# Measured on Argo CD v3.5.3: patching a generated Application while its")
		add("# ApplicationSet is live is reverted in under a second, so the generator has")
		add("# to stand down FIRST. applicationsSync: create-only is what stands it down;")
		add("# the controller then creates but never updates or deletes what it made.")
		for _, c := range p.Components {
			if c.Kind != "ApplicationSet" {
				continue
			}
			home, known := homes["ApplicationSet/"+c.Source]
			add("")
			add("echo %s", q(fmt.Sprintf("-- %s", c.Source)))
			if !known {
				add("echo %s", q(fmt.Sprintf(
					"ApplicationSet %s is not a Unit in any control Space, so it is still yours to edit on the cluster. Set spec.syncPolicy.applicationsSync to create-only before the patches below.", c.Source)))
			} else {
				add("echo %s", q(fmt.Sprintf(
					"%s is a Unit in %s. Retire it where ConfigHub keeps it, so the change is reviewed and survives the next sync:", c.Source, home.Space)))
				add("echo %s", q(fmt.Sprintf("  cub unit data --space %s %s > %s.yaml", home.Space, home.Unit, home.Unit)))
				add("echo %s", q("  # set spec.syncPolicy.applicationsSync: create-only"))
				add("echo %s", q("  #   and spec.generators: [{list: {elements: []}}], so it generates nothing:"))
				add("echo %s", q("  #   create-only never deletes, and one that still generates takes each"))
				add("echo %s", q("  #   Application back once it stands alone (measured on Argo CD v3.5.3)"))
				add("echo %s", q(fmt.Sprintf("  #   and annotate it %s: \"retired at handover; see cleanup.sh\"", retiredAnnotation)))
				add("echo %s", q(fmt.Sprintf("  cub unit update --space %s %s %s.yaml --change-desc 'Retire %s at handover'", home.Space, home.Unit, home.Unit, c.Source)))
				add("echo %s", q(fmt.Sprintf("  cub release publish %s", home.Space)))
				add("echo %s", q("  # then wait for the parent to sync it down before patching anything:"))
				show(fmt.Sprintf("get applicationset %s -o jsonpath='{.spec.syncPolicy.applicationsSync}'", c.Source))
			}
			if known {
				add("echo %s", q("Once it reads create-only, deliver each Application from its own Space, one stage at a time:"))
				add("echo %s", q("  bash move-applications.sh <stage>"))
				add("echo %s", q("It makes each one a Unit in "+home.Space+", reading its Space, and checks it arrived. By hand, it is:"))
			} else {
				add("echo %s", q("Once it reads create-only, point each Application at its own Space:"))
			}
			for _, st := range c.Stages {
				for _, v := range st.Variants {
					// A multi-source Application has no /spec/source to replace:
					// its sources go, and one source takes their place.
					ops := `{"op":"replace","path":"/spec/source","value":{"repoURL":"oci://<gateway>/space/%s","path":".","targetRevision":"latest"}}`
					if v.Path == "(multi-source)" {
						ops = `{"op":"remove","path":"/spec/sources"},{"op":"add","path":"/spec/source","value":{"repoURL":"oci://<gateway>/space/%s","path":".","targetRevision":"latest"}}`
					}
					show(fmt.Sprintf("patch application %s --type json -p '["+ops+"]'   # stage %s",
						v.Application, v.Space, st.Name))
					if v.Path != "" && v.Path != "(multi-source)" {
						add(`echo "    # checked at ${%s:-?}; once synced, its status.sync.revision should name that digest, or a newer release went out unchecked"`, digestVar(v.Space))
					}
				}
			}
		}
		add("")
		add("echo %s", q("Each Application keeps its name and its UID, so nothing is orphaned and no"))
		add("echo %s", q("workload restarts. The retired ApplicationSets stay in place, inert. Removing"))
		add("echo %s", q("them is a separate, later decision: cleanup.sh has the one safe way."))
		add("")
	}

	if hasApps {
		add(`step "%d/%d Point each Application at its own Space"`, step, total)
		add("# Each was checked above against the release it will read. One that a")
		add("# parent syncs is a Unit in that parent's control Space, and is changed")
		add("# there: patched on the cluster, the parent would put it back on its next")
		add("# reconcile. One applied by hand is patched here, as a root is.")
		byHome := map[string][]string{}
		var homeOrder []string
		for _, c := range p.Components {
			if c.Kind == "ApplicationSet" {
				continue
			}
			for _, st := range c.Stages {
				for _, v := range st.Variants {
					if v.Path == "" || strings.HasPrefix(v.Path, "(") {
						continue
					}
					if home, ok := homes["Application/"+v.Application]; ok {
						if _, seen := byHome[home.Space]; !seen {
							homeOrder = append(homeOrder, home.Space)
						}
						byHome[home.Space] = append(byHome[home.Space], v.Application)
						continue
					}
					add(`repoint %s %s %s`, q(v.Application), q(v.Space), q("stage "+st.Name))
				}
			}
		}
		for _, space := range homeOrder {
			apps := byHome[space]
			home := homes["Application/"+apps[0]]
			add("echo %s", q(fmt.Sprintf("-- %s: Units in %s, which %s syncs from ConfigHub", strings.Join(apps, ", "), space, home.Parent)))
			add("echo %s", q("apply wrote each Unit repointed at its Space. With the gateway filled in, change them there and publish, a reviewed change:"))
			files := map[string]bool{}
			for _, a := range apps {
				h := homes["Application/"+a]
				if files[h.File] {
					continue
				}
				files[h.File] = true
				src := filepath.ToSlash(filepath.Join("repointed", space, filepath.Base(h.File)))
				add(`mkdir -p handover-state/%s && sed "s|oci://<gateway>/|oci://${addr}/|" %s > handover-state/%s`, filepath.Dir(src), q(src), src)
				add(`echo "  cub unit update --space %s %s handover-state/%s --change-desc 'Point %s at ConfigHub'"`, space, h.Unit, src, h.Unit)
			}
			add(`echo "  cub release publish %s    # 'no changes were made' means it is published already"`, space)
			for _, a := range apps {
				for _, c := range p.Components {
					for _, st := range c.Stages {
						for _, v := range st.Variants {
							if v.Application == a {
								add(`echo "    # %s checked at ${%s:-?}; once synced, its status.sync.revision should name that digest, or a newer release went out unchecked"`, a, digestVar(v.Space))
							}
						}
					}
				}
			}
		}
		add("")
	}

	for _, w := range p.Windows {
		if w.Kind != "deny" || len(w.Applications) == 0 {
			continue
		}
		add("echo %s", q(fmt.Sprintf(
			"Note: AppProject %s denies syncing %s on schedule %q for %s. The repoint lands, but its first sync waits for the window to close.",
			w.Project, strings.Join(w.Applications, ", "), w.Schedule, w.Duration)))
	}
	add("")
	add("echo")
	add("echo %s", q("Done once every Application reports Synced from an oci:// source:"))
	show("get applications -o custom-columns=NAME:.metadata.name,SOURCE:.spec.source.repoURL,SYNC:.status.sync.status")
	add(`finished=1`)
	add("echo %s", q("Nothing was deleted. The way back, leaves first:"))
	add(`way_back all`)
	add("echo")
	add("echo %s", q("One more thing, measured on Argo CD v3.5.3: publishing a new release does NOT"))
	add("echo %s", q("reach the cluster on its own. Argo caches the digest it resolved for the tag, and"))
	add("echo %s", q("was still serving the previous release 90 seconds later. A hard refresh re-resolves"))
	add("echo %s", q("the tag to a digest and the release lands:"))
	show("annotate application <name> argocd.argoproj.io/refresh=hard --overwrite")
	add("echo %s", q("argobot does this for you: argobot.sh runs it beside Argo CD as the Targets' service account,"))
	add("echo %s", q("so it refreshes each Application reading a Space when that Space publishes, and records"))
	add("echo %s", q("each Application's live status on the release it synced. Without argobot, keep this running"))
	add("echo %s", q("beside the cluster instead: it asks for that refresh once per release, and records the"))
	add("echo %s", q("same live status, which is what the Healthy gate and change orders read:"))
	add(`echo "  cub argo status <what you planned, with the same flags> --prefix %s --kube-context $ctx --watch --hard-refresh"`, prefix)
	return strings.Join(L, "\n") + "\n"
}

// retiredAnnotation marks an ApplicationSet that a handover has stood down. It
// goes on the object, so it is visible both in ConfigHub and to whoever next
// reads the cluster and wonders why a generator is generating nothing.
const retiredAnnotation = "argo.confighub.com/retired"

// destVar is the environment variable naming the kubectl context of a cluster
// Argo deploys to.
func destVar(cluster string) string {
	return "DEST_CONTEXT_" + strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return '_'
	}, cluster)
}

// digestVar is the shell variable holding the release digest a variant was
// checked at.
func digestVar(space string) string {
	return "digest_" + strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return '_'
	}, space)
}

// unitWayBack is the commands that put back each Unit handover.sh has anyone
// change: every Application a variant stands for that a parent syncs, and
// every app of apps below the top. control/<space>/<file> is the copy apply
// wrote of the file as it was, so restoring it is exact. Parents' Spaces are
// published after their children's, leaves first.
func (p *Plan) unitWayBack(prefix string) []string {
	homes := p.unitHomes(prefix)
	type change struct{ space, unit, file string }
	var leaves, parents []change
	seen := map[string]bool{}
	take := func(list *[]change, h unitHome) {
		key := h.Space + "/" + h.Unit
		if seen[key] {
			return
		}
		seen[key] = true
		*list = append(*list, change{h.Space, h.Unit, filepath.ToSlash(filepath.Join("control", h.Space, filepath.Base(h.File)))})
	}
	for _, c := range p.Components {
		if c.Kind == "ApplicationSet" {
			continue
		}
		for _, st := range c.Stages {
			for _, v := range st.Variants {
				if h, ok := homes["Application/"+v.Application]; ok && v.Path != "" && !strings.HasPrefix(v.Path, "(") {
					take(&leaves, h)
				}
			}
		}
	}
	cs := p.controlSpaces(prefix)
	for i := len(cs) - 1; i >= 0; i-- {
		if h, ok := homes["Application/"+cs[i].Parent]; ok {
			take(&parents, h)
		}
	}
	var out []string
	emit := func(list []change) {
		var spaces []string
		published := map[string]bool{}
		for _, c := range list {
			out = append(out, fmt.Sprintf("cub unit update --space %s %s %s --change-desc 'Back to Git: %s'", c.space, c.unit, c.file, c.unit))
			if !published[c.space] {
				published[c.space] = true
				spaces = append(spaces, c.space)
			}
		}
		for _, sp := range spaces {
			out = append(out, "cub release publish "+sp)
		}
	}
	emit(leaves)
	emit(parents)
	if len(out) == 0 {
		out = append(out, "(none in this estate)")
	}
	return out
}
