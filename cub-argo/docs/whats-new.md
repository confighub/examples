# What's new in cub argo

Each release is tagged `cub-argo-v<version>` in confighub/examples and installs
with `cub plugin install confighub/examples@cub-argo-v<version> --name argo`.

## 0.5.0, 2026-12-08

**k8sbot replaces argobot.** argobot is k8sbot's name before its v0.2.0, and
its image gets no new releases. `cub argo apply` now writes `k8sbot.sh` in
place of `argobot.sh`; it installs k8sbot v0.2.14. If you ran `argobot.sh`,
upgrade and run `k8sbot.sh` once:

```bash
cub plugin upgrade argo@cub-argo-v0.5.0
cub argo apply <your inputs> --out <dir>
ARGOCD_CONTEXT=<context> CONFIGHUB_URL=<ConfigHub URL> bash <dir>/k8sbot.sh
```

Once k8sbot is running, `k8sbot.sh` removes the argobot an earlier `cub argo`
installed for these Targets: its Namespace, its RBAC, its Channel
`<prefix>-targets/argobot` and its keys. k8sbot does the same work under its
new name, on the Channel `<prefix>-targets/k8sbot`.

What changed:

- **k8sbot, from its own release.** `k8sbot.sh` applies k8sbot's manifest at
  the release it pins, with this estate's settings put in first, so a run
  that changes nothing leaves k8sbot running. `K8SBOT_VERSION` picks another
  release; `ARGOBOT_VERSION` is no longer read. k8sbot stores no facts about
  the cluster on a Target, since this Argo CD deploys to many.
- **It takes over nothing that is not its own.** `cub cluster attach` installs
  ConfigHub's own k8sbot in the same `k8sbot` Namespace. `k8sbot.sh` tells a
  bot is this estate's by the Channel it listens on: a k8sbot on any other
  Channel stops it before it changes anything, and an argobot on any other
  Channel stays.
- **`cleanup.sh` removes k8sbot too.** It signs in as the service account
  cleanup deletes, so it could no longer work. With `ARGOCD_CONTEXT`, cleanup
  removes this estate's k8sbot and its RBAC, and leaves any other.
- Help, guides and the scripts' messages say k8sbot. `cub argo status`, the
  route without a bot, is unchanged.

## 0.4.2, 2026-12-07

**Upgrade now if you use hub.confighub.com, or any ConfigHub from v0.10 on.**
On those, the `apply.sh` that 0.4.1 writes stops at its first
`cub unit create` with `unknown flag: --target`: ConfigHub v0.10 took
`--target` off Units. 0.4.2 also lets an agent run the scripts, and its
cleanup gets past the delete gate ConfigHub v0.11.27 puts on released Units.

```bash
cub plugin upgrade argo@cub-argo-v0.4.2
cub argo apply <your inputs> --out <dir>
```

Then run the scripts you use from `<dir>` as before. 0.4.2 is written for
ConfigHub v0.11.27 or later; hub.confighub.com runs v0.11.33.

What changed:

- **Units take their Space's release Target.** ConfigHub v0.10 made a Unit's
  Target read-only: a Unit is released to its Space's release Target. The
  scripts set that on each Space and no longer pass `--target` to
  `cub unit create`.
- **Agents can run the scripts.** From ConfigHub v0.11.31, with
  `CONFIGHUB_AGENT` set, `cub` refuses a write that does not say why it is
  made. Every write in the scripts now gives `--change-desc`, and so does
  every command they print for you to run. A test checks each generated script
  against the commands `cub` requires it for.
- **Cleanup gets past the Released gate.** From ConfigHub v0.11.27, a Release
  puts a delete gate on each Unit it deploys. `cleanup.sh` checks that nothing
  on a cluster reads its Spaces, as before, then deletes them with
  `cub space delete --recursive-force`. That passes every delete gate in them,
  including any you set yourself; the script says so.
- **Retiring one Unit takes three steps.** The way back from a move, and the
  way to remove a retired ApplicationSet, now print
  `cub unit update --empty`, then `cub release publish`, then
  `cub unit delete`, the order v0.11.27 needs.
- The ConfigHub SDK it is built with moves to v0.11.33.

## 0.4.1, 2026-10-26

**Upgrade if you handed an estate over with 0.4.0.** 0.4.0 had two credential
faults, and 0.4.1 fixes both:

- every run of `handover.sh` issued a new token of `<prefix>-delivery` and
  left the earlier ones valid;
- the token and argobot's private key were written with `kubectl apply`,
  which also stores them in the Secret's
  `kubectl.kubernetes.io/last-applied-configuration` annotation.

To clean up an estate 0.4.0 handed over, upgrade, write the scripts again
with the same `cub argo apply` command you ran before, and run two of them:

```bash
cub plugin upgrade argo@cub-argo-v0.4.1
cub argo apply <your inputs> --out <dir>
ARGOCD_CONTEXT=<context> CONFIGHUB_OCI=<gateway> bash <dir>/handover.sh
ARGOCD_CONTEXT=<context> CONFIGHUB_URL=<ConfigHub URL> bash <dir>/argobot.sh
```

`handover.sh` moves no Application that already reads ConfigHub. It issues
one token, writes it to the repo-creds Secret without the copy, and revokes
the tokens 0.4.0 issued. `argobot.sh` adds a key, writes argobot's Secret
without the copy, removes 0.4.0's key and restarts argobot.

What changed:

- **One token, kept.** The repo-creds Secret records its token's id as the
  annotation `confighub.com/token-jti`. A run keeps the token while ConfigHub
  lists it as live. Otherwise it issues one and, once the Secret holds it,
  revokes the estate's other tokens, the ones described
  `Argo CD, <prefix> estate`.
- **No copy in an annotation.** Both Secrets are written with
  `kubectl create`, or `kubectl replace` when they exist, never
  `kubectl apply`. `replace` also drops the copy 0.4.0 left. The token
  reaches the Secret through a file descriptor, not a heredoc, which bash
  before 5.1 writes to a temporary file.
- **argobot's key, kept or replaced.** argobot's Secret records its key's id
  as `confighub.com/key-id`. A run keeps the key while ConfigHub lists it.
  Otherwise, for a Secret 0.4.0 wrote or after the service account was made
  again, it adds a key, removes argobot's earlier keys on that context, and
  restarts argobot.
- Checked on 2026-10-26 on a kind cluster against ConfigHub v0.9.5,
  starting from Secrets as 0.4.0 writes them:
  - the first run left each Secret with only its own annotation, and revoked
    the earlier tokens and key;
  - a second run kept the token and the key;
  - after the service account was made again, a run replaced both.

## 0.4.0, 2026-10-26

- **A service account replaces the server worker.** ConfigHub is removing
  workers. `apply.sh` creates the service account `<prefix>-delivery`, with no
  organization role, and grants it `View`, `ViewChildren` and `EditChildren` on
  each Target, also on a Target an earlier `apply.sh` made. `handover.sh`
  issues a token of it with `cub serviceaccount token create` and writes the
  repo-creds Secret with the username `token` and the token as password.
  `argobot.sh` installs argobot v0.2.3, which runs as that service account with
  a key in its Secret and listens on the Channel `<prefix>-targets/argobot`,
  which the script creates; it refuses an `ARGOBOT_VERSION` before 0.2.
  `cleanup.sh` deletes the service account, which revokes its tokens and keys.
  An estate onboarded with an earlier version moves over by running `apply.sh`
  again, setting the repo-creds Secret `confighub-<prefix>-targets` to the
  username `token` and a token from
  `cub serviceaccount token create <prefix>-delivery`, and running `argobot.sh`
  again. After that nothing uses the worker.
- **`cub variant create` adds an Application again.** `apply.sh` marks the
  Target of Argo CD's own cluster with `confighub.com/cluster-controller: argo`
  and `confighub.com/apps-space`, the keys ConfigHub reads since v0.8.35
  (confighubai/confighub#5918). It used to write `confighub.com/argo-apps-space`,
  which ConfigHub no longer reads, so a variant made later got no Application.
  An estate onboarded earlier moves over by running `apply.sh` again.

## 0.3.3, 2026-10-25

- **The first release works on ConfigHub v0.9.** `apply.sh` stopped at the
  release step with HTTP 422, "requires approval, but no Revision was found to
  evaluate it on". `cub variant create` already gives each variant the base's
  head, so the change order made afterwards passes over every Unit of the base
  as AlreadyTaken and carries no Revision to approve. When the change order
  skipped every Unit of the base that way, `apply.sh` now publishes what the
  variant holds, which is what its own source renders and what the cluster runs
  today. Any other refusal still stops the script, so a change that carries
  Revisions still waits for its approval. A re-run reports the variant as
  released rather than failing. Run on hub.confighub.com with the beginner
  app of apps at confighub/examples 7f1b8f2f: a fresh run and a re-run both
  finished, and each variant has one release.

## 0.3.2, 2026-10-09

- **A recorded check judges health.** `cub argo check --fields --record`
  recorded a Pass whenever the objects and fields matched, even on an
  Application Argo CD reported Degraded. Now only a Healthy Application can be
  a Pass; a Degraded or Missing one is a rejection that says so; and one still
  Progressing or Suspended records nothing, since it is neither yet. The
  attestation's claims name the health. With `--record` the command now fails
  unless every check recorded a Pass, and `--json` carries the verdict. A check
  without `--record` is unchanged: it still answers whether a handover would
  change the cluster.
- **Sign-in advice fits a server with no identity provider.** The scripts said
  to run `cub auth login`; they now also give the form that signs in by key.
- **The guide says why argobot is a step of its own.**

## 0.3.1, 2026-10-09

Needs ConfigHub v0.8.2 or newer for live status. Built with ConfigHub SDK
v0.8.10.

- **Live status is recorded where ConfigHub now reads it.** From ConfigHub
  v0.8.2, live status lives on the Release, and the Healthy gate reads the
  newest published release of a Space and nothing else. `cub argo status` wrote
  the Space annotation `confighub.com/live-status`, which a current server does
  not read, so on an estate without argobot the gate never passed. It now
  records each reading on the release whose digest Argo CD synced, in
  ConfigHub's normalized words with Argo's own beside them, as argobot does. A
  reading of an older release is recorded on that release, and the command
  says the gate reads the newest. A reading that names no published release is
  recorded nowhere, and said.
- **A reading that is no longer true is withdrawn.** If the newest release
  holds a passing reading this reporter wrote and Argo CD now reports another
  release, or none, that reading is replaced, so the gate does not go on
  passing on it.
- **Applications with several sources are reported.** Argo CD lists one synced
  revision for each source; the one for the source that reads the Space is
  used. Before, such an Application had no revision to go by.
- **argobot's reading is left alone while it says the same.** argobot writes
  only when something changes, so an old reading of its is not a stopped
  reporter. It is replaced only when it is both old and different.
- **The gate's rule is the server's.** A release passes when it is synced and
  healthy with no operation running or failed. An Application Argo has run no
  sync operation on no longer counts against it.
- **argobot.sh installs an argobot that starts.** It installed argobot v0.1.7,
  which asks ConfigHub for its Targets by worker. From ConfigHub v0.7.0 a
  Target names no worker, so the server refuses the request and argobot exits,
  again and again. It now installs v0.1.9, which finds its Targets by grant.
- **A published release lands at once.** argobot v0.1.9 finds a moved estate's
  Applications by the Space their source reads, so it refreshes them when that
  Space publishes. Measured on a kind cluster with Argo CD v3.5.4: a release
  reached the cluster in under 20 seconds, where without argobot it waited
  157 seconds for Argo's own poll. The note saying releases still wait is gone.
- **Live status reaches the Release.** argobot records it on the Release, which
  takes `EditChildren` on the Target. `apply.sh` now grants it on the Targets
  it creates, and `argobot.sh` grants it on the ones an earlier `apply.sh`
  made, so an estate that is already onboarded needs only `argobot.sh` again.
- **handover.sh takes the address as its help gives it.** The help asks for
  `CONFIGHUB_OCI=oci://<gateway host>` and the script wrote the scheme again,
  so that form gave `oci://oci://…`. It now takes the address with or without
  the scheme, as `move-applications.sh` already did.

## 0.3.0, 2026-10-02

Needs `cub` and ConfigHub v0.7.0 or newer.

- **ConfigHub is asked through the SDK.** `cub argo check`, `check --record`
  and `status` read releases, revisions and Spaces, and write live status and
  attestations, through the ConfigHub SDK (v0.8.0) in the plugin's own process.
  They no longer run `cub` and read what it prints, so they do not need `cub`
  on the PATH and do not break when its output changes. They use the login
  `cub` passes a plugin, or the active context. The scripts `cub argo apply`
  writes still call `cub`: they are for you to read and run.
- **Targets without a worker.** `apply.sh` creates each Target the way `cub`
  v0.7.0 does, with no worker, provider or parameters. `cub argo` 0.2.0 fails
  against `cub` v0.7.0 at that step.
- **The never-delete line names generated Applications.** An ApplicationSet
  gives what it generates the resources finalizer whether or not its template
  names it, so `plan` warns about each of them, and knows the finalizer's
  `/foreground` and `/background` forms.
- **The guide says what repointing means**, with a diff of the one edit and
  what happens to each kind of object.

## 0.2.0, 2026-09-30

- **Live status without argobot.** `cub argo status [--watch] [--hard-refresh]`
  writes what each handed-over Application synced into its Space as
  `confighub.com/live-status`, in argobot's shape: `Synced` only at the newest
  published release's digest, `OutOfSync` naming what differs, `Unknown` until
  Argo has compared its ConfigHub source. `--hard-refresh` asks Argo, once per
  release, to read a release it cached past. A fresh argobot reading is left
  alone.
- **Estates on Argo CD's own cluster.** One that deploys only to `in-cluster`,
  and so has no cluster Secret, plans and onboards. A cluster generator with an
  empty selector includes `in-cluster`, as the ApplicationSet controller does.
- **Plain directories.** A source path with no kustomization is read as Argo
  reads it, recursively with `directory.recurse`, and both scripts render it the
  same way. An Application that names its tool (`directory`, `kustomize`,
  `plugin`) gets it, whatever files are at the path.
- **Plain Applications handed over.** `handover.sh` checks every Application,
  not only generated ones. A child of an app of apps is changed in its Unit (the
  edit is written for you); one applied by hand is repointed by the script. The
  way back restores each whole original source and prints the exact Unit
  restores.
- **The gateway credential is scoped to the estate**
  (`oci://<gateway>/space/<prefix>-`), so two estates on one gateway no longer
  collide, and `handover.sh` refuses a competing Secret.
- **`cleanup.sh` checks for itself.** With `ARGOCD_CONTEXT` it refuses while any
  Application reads a Space it would delete, and it removes the credential.
- **`e2e/run.sh`** runs the whole journey on a kind cluster of its own and
  compares every UID at each move.

## 0.1.0, 2026-09-30

The first release. An Argo CD estate onboards, hands over and reports back:

- **Plan and onboard.** `cub argo plan` reads a repository or a `kubectl get`
  export and shows the estate ConfigHub would govern: one base per
  ApplicationSet, one variant per generated Application, staged by a cluster
  label. `cub argo apply` writes `apply.sh`, which fills ConfigHub while Argo
  carries on reading Git, and `cleanup.sh`, which takes it back out.
- **Hand over without recreating anything.** `handover.sh` points `root` at
  ConfigHub and prints the reviewed edit that does the same for each app of
  apps. Before any workload's source moves, it checks every Application's
  release against the cluster it deploys to: every object Argo owns, and every
  field the release sets. It records each source first and prints the way
  back, leaves first.
- **A delivery object per variant.** `move-applications.sh` makes each
  Application an ApplicationSet generated into a Unit named after its
  variant's Space, reading it, one stage at a time; retired ApplicationSets
  generate nothing more. A cluster that joins later gets its Application from
  what the template renders for it.
- **Status back.** `argobot.sh` runs argobot beside Argo CD as the estate's
  own worker: live status on each variant, and each release landing at once
  (the refresh needs an argobot release with confighub/argobot#14).
- **Evidence.** `cub argo check --fields --record` records each verdict as a
  LiveCheck attestation on the revision it checked.
- **Joins.** Re-running `apply.sh` for a joining cluster leaves every released
  variant as ConfigHub holds it, and stops if the base holds a change one of
  them has not taken.

Run end to end on Argo CD v3.5.3 in kind against ConfigHub v0.6.8: see the
guide's "What has and has not been checked".
