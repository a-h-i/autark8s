// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/clustersync"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/homepath"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/runtimedir"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/synctrace"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func syncCommand() *cobra.Command {
	var check, filesOnly, verbose bool
	var traceFile string
	run := func(cmd *cobra.Command, args []string, trace *synctrace.Trace) error {
		cluster, err := clusterName(cmd, args)
		if err != nil {
			return err
		}
		root, err := flags.ProjectRoot(cmd)
		if err != nil {
			return err
		}
		trace.Project(root, cluster)
		p := model.Open(root)
		used, err := resolve(p, cluster)
		if err != nil {
			return err
		}
		env, err := tool.Watched(root, trace.Watch())
		if err != nil {
			return err
		}
		c, err := dns.For(cmd.Context(), env, used)
		if err != nil {
			return err
		}
		if check {
			files, err := entail.For(used, c.Bridge())
			if err != nil {
				return err
			}
			warn(cmd, p)
			nameStack(cmd, files)
			return checkFiles(cluster, files)
		}
		files, err := entail.ForSync(cmd.Context(), env, used, c.Bridge())
		if err != nil {
			return err
		}
		warn(cmd, p)
		if filesOnly {
			return writeFiles(cmd, env, cluster, files, c.Unstated())
		}
		s := sync{cmd: cmd, env: env, cluster: cluster, topology: used.Cluster, files: files, dns: c, verbose: verbose, trace: trace}
		return s.run()
	}
	cmd := &cobra.Command{
		Use:   "sync <cluster>",
		Short: "Bring a cluster in line with its topology",
		Long: "Renders the files that follow from the topology: the cluster's `cluster-vars.yaml` and `lb-pools.yaml`, `generated/observability-vars.yaml` and `repo-vars.yaml` in `kubernetes/settings/`, " +
			"and `kubernetes/<cluster>/controllers/generated/`, which lists TopoLVM with its storage classes while a node has a data disk, " +
			"trust-manager with the project's roots while `trust.roots` in `autark8s.yaml` names one, " +
			"and Alloy with the signals and the writer that `observability.ingest` in `autark8s.yaml` and `telemetry.signals` in the cluster's topology file give it. " +
			"While it does, the cluster's `controllers/kustomization.yaml` and `apps/kustomization.yaml` list the Component that points the platform's callers at the bundle. " +
			"A cluster that writes to the ingest of another cluster of the project gets its credential, `controllers/" + entail.CredentialFile + "`, from sync when it has no password: the user is the cluster's name and the password is random. " +
			"Sync brings that user into the list of users the ingest accepts, and a sync of the ingest's cluster brings in every cluster and the hosts. A password that is there is kept and the list follows it; a credential with another user, and that user's line, are left alone. No password is printed. " +
			"For an ingest outside the project you make the credential, and the cluster runs no Alloy until then. Sync lists the credential in the cluster's `controllers/kustomization.yaml`. A cluster that lists Alloy there itself gets none from sync. " +
			"The cluster that `observability.ingest` names gets LGTM from sync. Sync writes the starter files of its folders, `apps/lgtm/` and `configs/platform-monitoring/lgtm/`, where there is none, and never over a file of yours. It lists them once the cluster has `infra:envoy-gateway`, every file the folder's kustomization names is there with its values, and no other cluster of the project lists an LGTM. Until then it lists nothing and says what is missing. Nothing takes an LGTM out. " +
			"It also writes how long every LGTM of the project keeps its telemetry, from `observability.retention` in `autark8s.yaml` and `telemetry.retention` in each cluster's topology file, and names each period that becomes shorter: older data is deleted for good once Flux applies it. " +
			"While `etcd.backups` in the cluster's topology file states a schedule, sync writes `etcd-backup.yaml` and the folder `etcd-backup/` in `kubernetes/<cluster>/`, a job that takes an encrypted etcd snapshot, and says whose age keys open one; it needs the object store's credential in that folder first, and leaves it there when the schedule goes. " +
			"When the ingest's address is new, sync names every credential that will be sent there. " +
			"It also writes `talos/<cluster>/kubernetes-ca.crt` from the cluster's Talos secrets, decrypting the certificate only, so a run after a CA rotation brings it up to date. " +
			"Then shows one numbered list of what it will do to these files, the cluster's DNS, its Kubernetes version and its machines, in the order it does it. What is deleted is written `DELETE`, a node that restarts `RESTART`, a VM that is not running and would run again `START`, " +
			"and a change sync has no words for has its address in OpenTofu. What can cost data follows the list, just above the question. " +
			"`--verbose` first shows the name of each file, each DNS change, OpenTofu's whole plan and `talosctl`'s dry run; without it, OpenTofu's plan and the dry run are shown only when they fail.\n\n" +
			"`--trace <file>` records the run in a new file, to find out later what happened or to send to someone who helps: what sync read, the health of etcd and the nodes around an upgrade, the list, your answer, how each step ended, and each command with its arguments, its exit code and how long it took. " +
			"It is made to hold no secret: what a tool printed is left out, also where an error quotes it, and an argument that sync does not know as harmless is replaced. It does name hosts, addresses, domains and your own resources, so only you can read the file, and read it before you send it. It is written as the run goes, so a sync that is killed leaves what it had. Keep it out of git.\n\n" +
			"The DNS is what `dns` in `autark8s.yaml` and in the cluster's topology file state: the cluster's infra zone `<cluster>.<dns.infra.zone>` with its delegation and the record of `api_hostname`, the app zones in its `dns.app_zones`, and the grants of its `dns.writers`. " +
			"The zone of the domain, `dns.infra.zone`, is made at `dns.infra.provider` and delegated from `dns.infra.parent` first, when that is set and the provider's driver can make zones; otherwise it is yours to make, and sync stops before it changes anything while it is missing. " +
			"Each provider's driver, `autark8s-dns-<driver>`, makes them with the credentials of `dns.providers.<name>.credentials`, decrypted into memory. " +
			"It writes a TXT marker beside each record it makes, marks an existing unmarked record whose values match what the cluster wants, and changes or deletes only the records its markers say are the cluster's. It never deletes a zone, and it refuses an OpenTofu plan that deletes a DNS resource it didn't make; apply that by hand with `autark8s cluster tofu <cluster> -- apply`. " +
			"Where a driver lacks a capability, the dry run says what it does in its place. The DNS is made after an upgrade, and before the files are written and the plan applied.\n\n" +
			"A `dns.tf` in the cluster's OpenTofu root cannot be used alongside `dns.infra.provider`: `cluster sync` refuses before decrypting credentials, changing DNS, writing files, or running OpenTofu, and names the `v0.2` migration runbook and the manual `state rm` step. Without `dns.infra.provider`, a cluster's own `dns.tf` and its OpenTofu state stay untouched.\n\n" +
			"In a terminal it asks before it changes anything; elsewhere it changes nothing without `--apply`. Where it would upgrade, though, `talosctl`'s dry run comes before the question: with or without `--apply`, and whatever you answer, it pulls the new images onto every node and applies each control plane's machine config again. " +
			"It upgrades Kubernetes where it must, then writes the files and applies the plan it showed; the files stay written when the apply fails. Commit and push them, and Flux applies them.\n\n" +
			"Don't edit the project while a sync runs. It makes the changes it showed, also over an edit of a file it writes, and an edit of the topology waits for the next sync.\n\n" +
			"When the last data disk goes, TopoLVM goes with it. The dry run names that, and lists the TopoLVM volumes the cluster still holds when it can read them. " +
			"It names it too when trust-manager comes or goes.\n\n" +
			"Sync also upgrades Kubernetes. On every run of a cluster that exists it reads from each node's machine config which version it names, a node the plan makes aside. Where only the upgrade keeps the cluster from `kubernetes_version`, because the plan gives no node the version or changes a node's config while one is a minor behind, sync upgrades first, as `autark8s cluster upgrade <cluster>` does, with `talosctl`'s dry run and the checks, and then applies the plan it showed. " +
			"It asks one question for both, and `--apply` does both without asking. A plan with nothing to apply upgrades too. When the upgrade fails or is interrupted, nothing of the plan is applied, and sync says how to carry on: with `autark8s cluster upgrade <cluster>`, then another sync. When the dry run fails and the plan also changes a machine config, it says how to apply a fix that is among those changes: with `kubernetes_version` set back first. " +
			"It starts no upgrade beside a lost node or without etcd's quorum, never runs an upgrade to an older version and skips no minor. " +
			"Where it does not upgrade, it refuses a plan that breaks Kubernetes's version skew policy, and one that makes and changes no node while a node is newer than the file, and says the way on. Within a minor it refuses no change of a node, and says which nodes the plan also moves to the file's version. A node that does not answer within 20 seconds is named and not checked; with none answering, sync says so, and neither refuses nor upgrades.\n\n" +
			"A data disk or a node you remove from the topology loses its volumes when the plan is applied. Before it asks, the command lists each volume the plan deletes or replaces.\n\n" +
			"`--check` and `--files-only` run no OpenTofu and need no cluster, so the `repo` role can use them. They leave `kubernetes-ca.crt` as it is, and make no DNS. " +
			"Both ask the DNS providers' drivers, without their credentials, so the drivers must be installed; `--check` refuses DNS that needs a capability a driver lacks. " +
			"`--check` needs no age key, so it does not see an ingest's list that is behind. `--files-only` needs one only to add a provider's key to TSIG files that exist, to copy one TSIG file's key into the other, or to fill in a credential file with empty values; without one it leaves the ingest's list to an admin's `autark8s cluster sync <ingest>`, and says so when it made a password.",
		Example:           "  autark8s cluster sync ci\n  autark8s cluster sync ci --verbose\n  autark8s cluster sync ci --apply --trace ~/ci-sync.trace\n  autark8s cluster sync ci --check",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("trace") {
				return run(cmd, args, nil)
			}
			return traced(cmd, homepath.Expand(traceFile), func(trace *synctrace.Trace) error { return run(cmd, args, trace) })
		},
	}
	interact.AddApply(cmd)
	cmd.Flags().BoolVar(&check, "check", false, "only check the rendered files: name each that doesn't match the topology, and exit 1 when one doesn't")
	cmd.Flags().BoolVar(&filesOnly, "files-only", false, "only write the rendered files, without asking")
	cmd.Flags().BoolVar(&verbose, "verbose", false, "also show the name of each file, each DNS change, OpenTofu's whole plan and talosctl's dry run, before the list")
	cmd.Flags().StringVar(&traceFile, "trace", "", "record what the sync read, planned and ran in this new file, without secrets")
	cmd.MarkFlagsMutuallyExclusive("check", "files-only", "apply")
	cmd.MarkFlagsMutuallyExclusive("check", "files-only", "verbose")
	cmd.MarkFlagsMutuallyExclusive("check", "files-only", "trace")
	return cmd
}

// traced runs the sync with a trace in a new file at path, which ends with how the sync ended, a crash included.
func traced(cmd *cobra.Command, path string, run func(*synctrace.Trace) error) error {
	trace, err := synctrace.Create(path, cmd.Root().Version)
	if err != nil {
		return fmt.Errorf("--trace: %w", err)
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "recording this sync in %s: what tools print is left out, but it names hosts, addresses and domains: read it before you send it\n", printable.Text(path))
	ended := errors.New("the sync crashed")
	defer func() {
		if fault := trace.End(ended); fault != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "the trace is not whole: %v\n", fault)
		}
	}()
	ended = run(trace)
	return ended
}

// resolve is the cluster with all it refers to.
func resolve(p *model.Project, cluster string) (*model.Resolved, error) {
	c, err := p.Cluster(cluster)
	if err != nil {
		return nil, err
	}
	return c.Resolve()
}

func checkFiles(cluster string, files entail.Plan) error {
	if len(files.Changes) == 0 {
		return nil
	}
	var stale strings.Builder
	if files.Snapshots.Rekeyed {
		stale.WriteString("\n  its etcd snapshots still go to the old age keys, not to those of " + report.SnapshotKeys(files.Snapshots))
	}
	for _, c := range files.Changes {
		fmt.Fprintf(&stale, "\n  would %s %s", c.Action, c.Path)
	}
	return fmt.Errorf("%s's files don't match its topology: run `autark8s cluster sync %s`%s", cluster, cluster, stale.String())
}

func writeFiles(cmd *cobra.Command, env tool.Env, cluster string, files entail.Plan, unstated []string) error {
	nameRetention(cmd, files)
	nameEffects(cmd, cluster, files)
	nameUnstated(cmd, cluster, files, unstated)
	if len(files.Changes) == 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "%s's files match its topology\n", cluster)
		return nil
	}
	return write(cmd, env, files)
}

// nameEffects says what the files leave out of the cluster, and what they add to it or take away, for a run that asks the cluster
// nothing.
func nameEffects(cmd *cobra.Command, cluster string, files entail.Plan) {
	nameUnwritten(cmd, cluster, files)
	nameStack(cmd, files)
	nameAlloy(cmd, cluster, files)
	if files.RemovesTopoLVM {
		nameRemoval(cmd.OutOrStdout(), cluster)
		fmt.Fprintln(cmd.OutOrStdout(), "  "+volumesWarning)
	}
	nameTrustRoots(cmd.OutOrStdout(), cluster, files.TrustRoots)
	nameSnapshots(cmd, cluster, files.Snapshots, true)
	nameTenants(cmd, files)
}

// nameStack says what the LGTM of the ingest's cluster waits for, or that the files add it.
func nameStack(cmd *cobra.Command, files entail.Plan) {
	for _, line := range report.Stack(files.Stack, files.Tenants) {
		fmt.Fprintln(cmd.OutOrStdout(), "lgtm: "+line)
	}
}

// nameTenants says which tenants leave the ingest, and what its Slack file leaves to do.
func nameTenants(cmd *cobra.Command, files entail.Plan) {
	for _, line := range report.Tenants(files.Tenants) {
		fmt.Fprintln(cmd.OutOrStdout(), "tenants: "+line)
	}
}

// nameRetention says which periods become shorter, before anything else a command says.
func nameRetention(cmd *cobra.Command, files entail.Plan) {
	for _, line := range report.Retention(files.Retention) {
		fmt.Fprintln(cmd.OutOrStdout(), line)
	}
}

// nameUnwritten names each DNS provider that lacks its writer file, and any opted-in ACME issuer waiting on a cluster with no DNS provider.
func nameUnwritten(cmd *cobra.Command, cluster string, files entail.Plan) {
	what := "external-dns"
	if files.HasACMEIssuers {
		what = "external-dns or DNS-01 solver"
	}
	for _, p := range files.Unwritten {
		fmt.Fprintf(cmd.OutOrStdout(), "dns: no %s for %s: run `autark8s cluster dns writer add %s %s`\n", what, p, cluster, p)
	}
	if len(files.WaitingACMEIssuers) > 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "dns: no DNS-01 solver for %s: no DNS provider covers %s yet (configure dns.infra.provider or dns.app_zones and its writer file)\n", strings.Join(files.WaitingACMEIssuers, ", "), cluster)
	}
}

// nameUnstated names the command that states an identity, for each writer the cluster has that sync could grant its zones to.
func nameUnstated(cmd *cobra.Command, cluster string, files entail.Plan, unstated []string) {
	for _, p := range unstated {
		if slices.Contains(files.Unwritten, p) {
			continue
		}
		fmt.Fprintf(cmd.OutOrStdout(), "info: dns.writers.%s is unset; grant zones automatically with `autark8s cluster dns writer add %s %s --writer <principal>` (leave unset if the writer already has its rights)\n", p, cluster, p)
	}
}

// nameAlloy says what keeps the cluster from the Alloy the project's ingest would give it, and what goes with one it loses.
func nameAlloy(cmd *cobra.Command, cluster string, files entail.Plan) {
	if files.Alloy.Removed {
		rules := "its alert rules are"
		if files.Alloy.RemovedHostRules {
			rules = "its alert rules and the hosts' are"
		}
		fmt.Fprintf(cmd.OutOrStdout(), "this removes Alloy from %s: it sends nothing, and %s no longer synced\n", cluster, rules)
	}
	for _, line := range report.Alloy(cluster, files.Alloy) {
		fmt.Fprintln(cmd.OutOrStdout(), "alloy: "+line)
	}
	if line := report.Resent(files.Resent); line != "" {
		fmt.Fprintln(cmd.OutOrStdout(), line)
	}
	for _, line := range report.Passwords(files.Passwords) {
		fmt.Fprintln(cmd.OutOrStdout(), "alloy: "+line)
	}
}

// bundleWarning says what becomes of a pod that mounts the bundle once it is gone.
const bundleWarning = "the ConfigMap and the Secret autark8s-trust-roots leave every namespace: a pod of yours that mounts either without optional: true won't start again, and a Postgres object store of yours that names the Secret as its endpointCA needs it taken out first"

// volumesWarning says what Flux does to the volumes of a cluster that loses TopoLVM.
const volumesWarning = "make sure no valuable data is left on its TopoLVM volumes before Flux applies this change from main"

// nameRemoval says that the files take TopoLVM out of the cluster.
func nameRemoval(out io.Writer, cluster string) {
	fmt.Fprintf(out, "this removes TopoLVM from %s: its storage classes and its node pods\n", cluster)
	fmt.Fprintln(out, "  remove your own patches of its storage classes too, such as the one that makes a class the default")
}

// nameTrustRoots says that the files add the trusted roots' part to the cluster, or take it out.
func nameTrustRoots(out io.Writer, cluster string, action entail.Action) {
	switch action {
	case entail.Create:
		fmt.Fprintf(out, "this adds trust-manager to %s, with a bundle of the public roots and the project's in every namespace\n", cluster)
	case entail.Remove:
		fmt.Fprintf(out, "this removes trust-manager and its bundle from %s, and the platform's patches that read it from the controllers and apps layers\n", cluster)
		fmt.Fprintln(out, "  "+bundleWarning)
	}
}

// nameSnapshots says that the files add the etcd snapshots' schedule to the cluster, take it out, or change who can open one.
func nameSnapshots(cmd *cobra.Command, cluster string, snapshots entail.Snapshots, filesOnly bool) {
	for _, line := range report.Snapshots(cluster, snapshots, filesOnly) {
		fmt.Fprintln(cmd.OutOrStdout(), line)
	}
}

// write makes the changes to the files and names each it made.
func write(cmd *cobra.Command, env tool.Env, files entail.Plan) error {
	return report.Save(cmd.Context(), cmd.OutOrStdout(), env, files)
}

// sync is one run of cluster sync.
type sync struct {
	cmd      *cobra.Command
	env      tool.Env
	cluster  string
	topology topology.Cluster
	files    entail.Plan
	dns      dns.Cluster
	verbose  bool
	trace    *synctrace.Trace
}

// gathered is what a sync read to make its plan from.
type gathered struct {
	dns  dns.Plan
	root tofu.Root
	// vms is whether OpenTofu's plan, machines, has a change; it is saved in planFile.
	vms      bool
	machines tofu.Plan
	planFile string
	// private is the run's private folder.
	private string
	// nothing says what a sync without another change leaves.
	nothing string
}

func (s *sync) run() error {
	ctx, out, errOut := s.cmd.Context(), s.cmd.OutOrStdout(), s.cmd.ErrOrStderr()
	s.nameNotices()
	s.trace.Files(s.files.Changes)
	found, remove, err := s.gather(ctx)
	defer remove()
	if err != nil {
		return s.withoutPlan(err)
	}
	facts, err := clustersync.GatherVersions(ctx, s.env, s.topology, found.private,
		clustersync.Facts{DNS: !found.dns.Empty(), Files: len(s.files.Changes) > 0, VMs: found.vms, Machines: found.machines.Machines()})
	if err != nil {
		return err
	}
	s.trace.Read(facts)
	for _, line := range facts.Lines() {
		fmt.Fprintln(errOut, line)
	}
	if err := facts.Refusal(); err != nil {
		return err
	}
	warnings, err := s.warnings(ctx, found.private, found.machines)
	if err != nil {
		return err
	}
	var kubernetes clustersync.Kubernetes
	if facts.Upgrades() {
		// A reader of the output that is gone must not end the command before talosctl does.
		broken := make(chan os.Signal, 1)
		signal.Notify(broken, syscall.SIGPIPE)
		defer signal.Stop(broken)
		if kubernetes, err = newKubernetes(s.cmd, s.env, s.topology, found.private); err != nil {
			return err
		}
		kubernetes.Quiet = !s.verbose
		kubernetes.Checked = s.trace.Checked
	}
	plan, err := syncplan.New(clustersync.Sync(facts, clustersync.Changes{
		Kubernetes: kubernetes, DNS: found.dns, Files: s.files,
		WriteFiles: func(ctx context.Context) error { return report.Overwrite(ctx, out, s.env, s.files) },
		VMs:        found.root, Machines: found.machines, PlanFile: found.planFile, Out: out, ErrOut: errOut, Upgraded: s.trace.Upgraded,
	}))
	if err != nil {
		return err
	}
	if plan.Len() == 0 {
		fmt.Fprint(out, warnings)
		fmt.Fprintf(out, "%s matches its topology: %s\n", s.cluster, found.nothing)
		return nil
	}
	question, unchanged := "make these changes to "+s.cluster+"?", found.nothing
	if facts.Upgrades() {
		question = fmt.Sprintf("upgrade %s to Kubernetes %s?", s.cluster, s.topology.KubernetesVersion)
		if plan.Len() > 1 {
			question = fmt.Sprintf("upgrade %s to Kubernetes %s and then make these changes?", s.cluster, s.topology.KubernetesVersion)
		}
		unchanged = fmt.Sprintf("%s: %s still runs Kubernetes %s", unchanged, s.cluster, facts.From())
	}
	return s.make(plan, warnings, question, unchanged)
}

// nameNotices says what the files leave to the operator.
func (s *sync) nameNotices() {
	if s.verbose {
		s.nameFiles(s.files.Changes)
	}
	nameUnwritten(s.cmd, s.cluster, s.files)
	nameUnstated(s.cmd, s.cluster, s.files, s.dns.Unstated())
	nameStack(s.cmd, s.files)
	nameAlloy(s.cmd, s.cluster, s.files)
	nameTenants(s.cmd, s.files)
	// This run needs an admin's key, so a list it does not open is worth a line.
	if p := s.files.Passwords; len(p.Made) == 0 && len(p.Unopened) > 0 && (p.NoList || slices.Contains(p.Unopened, p.List)) {
		fmt.Fprintln(s.cmd.OutOrStdout(), "alloy: "+report.NotCompared(p))
	}
}

// gather reads the DNS, the Kubernetes CA, which it adds to the files, and OpenTofu's plan, and says what each leaves to the
// operator. remove takes the private folder away, also after an error.
func (s *sync) gather(ctx context.Context) (found gathered, remove func(), err error) {
	out, errOut, remove := s.cmd.OutOrStdout(), s.cmd.ErrOrStderr(), func() {}
	before := clustersync.GatherBeforePlan(ctx, s.env, s.cluster, s.dns)
	if before.DNSErr != nil {
		return found, remove, before.DNSErr
	}
	found.dns = before.DNS
	s.nameDNS(found.dns)
	if before.CAErr != nil {
		return found, remove, before.CAErr
	}
	named := len(s.files.Changes)
	if err := s.files.WithCA(access.CAFile(s.cluster), before.CA); err != nil {
		return found, remove, err
	}
	s.trace.Files(s.files.Changes[named:])
	if s.verbose {
		s.nameFiles(s.files.Changes[named:])
	}
	nameSnapshots(s.cmd, s.cluster, s.files.Snapshots, false)

	fmt.Fprintf(errOut, "waiting for OpenTofu's plan of %s\n", s.cluster)
	if found.root, err = tofu.OpenCluster(ctx, s.env, s.cluster); err != nil {
		return found, remove, err
	}
	lockChanged, err := found.root.Init(ctx)
	if err != nil {
		return found, remove, err
	}
	found.nothing = "nothing changed"
	if lockChanged {
		fmt.Fprintf(out, "changed %s: commit it\n", found.root.LockFile())
		found.nothing = "nothing else changed"
	}
	private, remove, err := runtimedir.Private(ctx, s.env, s.cluster)
	if err != nil {
		return found, func() {}, err
	}
	found.private, found.planFile = private, filepath.Join(private, "plan")
	found.vms, found.machines, err = clustersync.GatherVMs(ctx, found.root, s.cluster, found.planFile, s.verbose, out, errOut)
	return found, remove, err
}

// make previews the plan, lists it with the warnings below it, asks, runs it, and says what it leaves to do.
func (s sync) make(plan syncplan.Plan, warnings, question, unchanged string) error {
	ctx, out := s.cmd.Context(), s.cmd.OutOrStdout()
	if err := plan.Preview(ctx); err != nil {
		return err
	}
	s.trace.Planned(plan)
	changes := "1 change"
	if n := plan.Len(); n > 1 {
		changes = fmt.Sprintf("%d changes", n)
	}
	fmt.Fprintf(out, "\n%s: %s\n\n%s\n\n", s.cluster, changes, strings.Join(plan.List(), "\n"))
	if plan.Len() > 1 {
		fmt.Fprint(out, "If a step fails, those after it are not started.\n\n")
	}
	fmt.Fprint(out, warnings)
	session := interact.New(s.cmd)
	given, answer := session.ApplyGiven(), "no"
	yes, err := session.Confirm(question, unchanged)
	switch {
	case err != nil:
		answer = "no answer"
	case given:
		answer = "yes, by --apply"
	case yes:
		answer = "yes"
	case !session.CanConfirm():
		answer = "not asked, without a terminal or --apply"
	}
	s.trace.Answered(question, answer)
	if err != nil || !yes {
		return err
	}
	ended := plan.Execute(ctx, s.trace.Step)
	if ended.Done(clustersync.FilesStep) {
		fmt.Fprintln(out, "commit and push these files: Flux applies them")
	}
	err = ended.Err()
	if err != nil && ended.Done(clustersync.KubernetesStep) {
		fmt.Fprintf(s.cmd.ErrOrStderr(), "%s runs Kubernetes %s, but this plan was not applied in full: run `autark8s cluster sync %s` again, which shows a new one\n", s.cluster, s.topology.KubernetesVersion, s.cluster)
	}
	return err
}

// nameFiles names the files that would change.
func (s sync) nameFiles(changes []entail.Change) {
	for _, c := range changes {
		fmt.Fprintf(s.cmd.OutOrStdout(), "would %s %s\n", c.Action, c.Path)
	}
}

// nameDNS prints what the DNS leaves to the operator, and with --verbose each change, which the list sums up.
func (s sync) nameDNS(plan dns.Plan) {
	var printed strings.Builder
	plan.Print(&printed)
	for line := range strings.Lines(printed.String()) {
		if s.verbose || !strings.HasPrefix(line, "dns: would ") {
			fmt.Fprint(s.cmd.OutOrStdout(), line)
		}
	}
}

// warnings are what the plan can cost: telemetry, what a component takes with it, and volumes.
func (s sync) warnings(ctx context.Context, private string, plan tofu.Plan) (string, error) {
	var lines strings.Builder
	for _, line := range report.Retention(s.files.Retention) {
		fmt.Fprintln(&lines, line)
	}
	if s.files.RemovesTopoLVM {
		nameRemoval(&lines, s.cluster)
		s.nameVolumes(ctx, &lines, private)
	}
	nameTrustRoots(&lines, s.cluster, s.files.TrustRoots)
	s.nameDeleted(&lines, plan.DeletedVolumes())
	return lines.String(), ctx.Err()
}

// nameDeleted lists the volumes the plan deletes, those it replaces apart, with what happens to the data on them.
func (s sync) nameDeleted(out io.Writer, deleted []tofu.DeletedVolume) {
	for _, group := range []struct {
		replaced       bool
		title, warning string
	}{
		{false, "this deletes volumes of " + s.cluster + ":", "make sure no valuable data is left on these disks before you apply"},
		{true, "this replaces volumes of " + s.cluster + ":", "the data does not move to the new volume"},
	} {
		titled, disks := false, false
		for _, v := range deleted {
			if v.Replaced != group.replaced {
				continue
			}
			if !titled {
				fmt.Fprintln(out, group.title)
				titled = true
			}
			fmt.Fprintln(out, "    "+v.Name)
			disks = disks || !v.ISO
		}
		if disks {
			fmt.Fprintln(out, "  "+group.warning)
		}
	}
	for _, v := range deleted {
		if v.ControlPlane != "" {
			fmt.Fprintf(out, "%s is a control plane: its etcd member is lost and is not removed for you; this can break quorum\n", v.ControlPlane)
		}
	}
}

// withoutPlan is the error of a run that ends before it has a plan; it names the files and says how to write them all the same.
func (s sync) withoutPlan(err error) error {
	if len(s.files.Changes) > 0 && s.cmd.Context().Err() == nil {
		if !s.verbose {
			s.nameFiles(s.files.Changes)
		}
		fmt.Fprintf(s.cmd.ErrOrStderr(), "the files are not written: `autark8s cluster sync %s --files-only` writes them without OpenTofu\n", s.cluster)
	}
	return err
}

// nameVolumes lists the cluster's TopoLVM volumes with a warning, or says why it can't.
func (s sync) nameVolumes(ctx context.Context, out io.Writer, private string) {
	volumes, err := clustersync.GatherVolumes(ctx, s.env, s.topology, private)
	switch {
	case ctx.Err() != nil:
	case err != nil:
		fmt.Fprintf(out, "  could not list %s's TopoLVM volumes: %v\n  %s\n", s.cluster, err, volumesWarning)
	case len(volumes) > 0:
		fmt.Fprintf(out, "  %s holds TopoLVM volumes:\n    %s\n  %s\n", s.cluster, strings.Join(volumes, "\n    "), volumesWarning)
	}
}
