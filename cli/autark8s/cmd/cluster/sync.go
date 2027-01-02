// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/planrun"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/clustersync"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/effects"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/homepath"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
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
			"Before the Kubernetes dry run, it shows one numbered list of the planned changes to these files, the cluster's DNS, its Kubernetes version and its machines, in the order it applies them. What is deleted is written `DELETE`, a node that restarts `RESTART`, a VM that is not running and would run again `START`, " +
			"and a change sync has no words for has its address in OpenTofu. What can cost data follows the list, just above the question. " +
			"`--verbose` shows the name of each file, each DNS change and OpenTofu's whole plan before the list, and `talosctl`'s dry run after it. Otherwise OpenTofu's plan and the dry run are shown only when they fail.\n\n" +
			"`--trace <file>` records the run in a new file, to find out later what happened or to send to someone who helps: what sync read, the health of etcd and the nodes around an upgrade, the list, your answer, how each step ended, and each command with its arguments, its exit code and how long it took. " +
			"It is made to hold no secret: what a tool printed is left out, also where an error quotes it, and an argument that sync does not know as harmless is replaced. It does name hosts, addresses, domains and your own resources, so only you can read the file, and read it before you send it. It is written as the run goes, so a sync that is killed leaves what it had. Keep it out of git.\n\n" +
			"The DNS is what `dns` in `autark8s.yaml` and in the cluster's topology file state: the cluster's infra zone `<cluster>.<dns.infra.zone>` with its delegation and the record of `api_hostname`, the app zones in its `dns.app_zones`, and the grants of its `dns.writers`. " +
			"The zone of the domain, `dns.infra.zone`, is made at `dns.infra.provider` and delegated from `dns.infra.parent` first, when that is set and the provider's driver can make zones; otherwise it is yours to make, and sync stops before it changes anything while it is missing. " +
			"Each provider's driver, `autark8s-dns-<driver>`, makes them with the credentials of `dns.providers.<name>.credentials`, decrypted into memory. " +
			"It writes a TXT marker beside each record it makes, marks an existing unmarked record whose values match what the cluster wants, and changes or deletes only the records its markers say are the cluster's. It never deletes a zone, and it refuses an OpenTofu plan that deletes a DNS resource it didn't make; apply that by hand with `autark8s cluster tofu <cluster> -- apply`. " +
			"Where a driver lacks a capability, the dry run says what it does in its place. The DNS is made after an upgrade, also one that failed, and before the files are written and the plan applied. When it fails, the files are written all the same, and the plan is not applied.\n\n" +
			"A `dns.tf` in the cluster's OpenTofu root cannot be used alongside `dns.infra.provider`: `cluster sync` refuses before decrypting credentials, changing DNS, writing files, or running OpenTofu, and names the `v0.2` migration runbook and the manual `state rm` step. Without `dns.infra.provider`, a cluster's own `dns.tf` and its OpenTofu state stay untouched.\n\n" +
			"In a terminal it asks before it changes anything; elsewhere it changes nothing without `--apply`. Where it would upgrade, though, `talosctl`'s dry run comes before the question: with or without `--apply`, and whatever you answer, it pulls the new images onto every node and applies each control plane's machine config again. " +
			"It upgrades Kubernetes where it must, then writes the files and applies the plan it showed; the files stay written when the apply fails. Commit and push them, and Flux applies them.\n\n" +
			"Don't edit the project while a sync runs. It makes the changes it showed, also over an edit of a file it writes, and an edit of the topology waits for the next sync.\n\n" +
			"When the last data disk goes, TopoLVM goes with it. The dry run names that, and lists the TopoLVM volumes the cluster still holds when it can read them. " +
			"It names it too when trust-manager comes or goes.\n\n" +
			"Sync also upgrades Kubernetes. On every run of a cluster that exists it reads from each node's machine config which version it names, a node the plan makes aside. Where only the upgrade keeps the cluster from `kubernetes_version`, because the plan gives no node the version or changes a node's config while one is a minor behind, sync upgrades first, as `autark8s cluster upgrade <cluster>` does, with `talosctl`'s dry run and the checks, and then applies the plan it showed. " +
			"It asks once. After a yes or `--apply` it first saves a fresh etcd snapshot as `<cluster>-<time>.snap.zst.age` in the current folder, encrypted to the admins in `autark8s.yaml`. Even a dry run needs a writable folder and an admin age key when the plan includes an upgrade. If the snapshot fails, sync still makes the DNS and writes the files, but holds Kubernetes and the machines. Fix the cause and sync again. A plan with nothing else to apply upgrades too. When the upgrade fails, the DNS and the files are made all the same, and the machines are held. When you interrupt it, nothing more starts. Sync then says what was made, and how to go on: with `autark8s cluster upgrade <cluster>`, then another sync. When the dry run fails and the plan also changes a machine config, it says how to apply a fix that is among those changes: with `kubernetes_version` set back first. " +
			"When the plan starts a stopped VM or brings back a missing node, sync leaves the upgrade for another sync once the nodes are ready. It starts no upgrade without a verified majority of healthy etcd voters, never runs an upgrade to an older version and skips no minor. " +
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
	cmd.Flags().BoolVar(&verbose, "verbose", false, "also show the name of each file, each DNS change, OpenTofu's whole plan and talosctl's dry run")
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
		if shown, ok := ended.(*planrun.Shown); ok {
			ended = shown.Err
		}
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
		stale.WriteString("\n  its etcd snapshots still go to the old age keys, not to those of " + effects.SnapshotKeys(files.Snapshots))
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
	printLines(cmd, effects.StoppedDNS(cluster, files))
	nameUnwritten(cmd, cluster, files)
	if files.SelfSignsIngest {
		fmt.Fprintln(cmd.OutOrStdout(), effects.SelfSignedIngest(cluster))
	}
	nameStack(cmd, files)
	nameAlloy(cmd, cluster, files)
	if files.RemovesTopoLVM {
		printLines(cmd, append(effects.TopoLVMRemoved(cluster), "  "+effects.VolumesWarning))
	}
	printLines(cmd, effects.TrustRoots(cluster, files.TrustRoots))
	printLines(cmd, effects.Snapshots(cluster, files.Snapshots, true))
	nameTenants(cmd, files)
}

// nameStack says what the LGTM of the ingest's cluster waits for, or that the files add it.
func nameStack(cmd *cobra.Command, files entail.Plan) {
	for _, line := range effects.Stack(files.Stack, files.Tenants) {
		fmt.Fprintln(cmd.OutOrStdout(), "lgtm: "+line)
	}
}

// nameTenants says which tenants leave the ingest, and what its Slack file leaves to do.
func nameTenants(cmd *cobra.Command, files entail.Plan) {
	for _, line := range effects.Tenants(files.Tenants) {
		fmt.Fprintln(cmd.OutOrStdout(), "tenants: "+line)
	}
}

// nameRetention says which periods become shorter, before anything else a command says.
func nameRetention(cmd *cobra.Command, files entail.Plan) {
	printLines(cmd, effects.Retention(files.Retention))
}

// nameUnwritten names each DNS provider that lacks its writer file, and the ACME issuers that wait for a provider.
func nameUnwritten(cmd *cobra.Command, cluster string, files entail.Plan) {
	printLines(cmd, effects.Unwritten(cluster, files))
}

// nameUnstated names the command that states an identity, for each writer without one.
func nameUnstated(cmd *cobra.Command, cluster string, files entail.Plan, unstated []string) {
	printLines(cmd, effects.Unstated(cluster, files, unstated))
}

// nameAlloy says what keeps the cluster from the Alloy the project's ingest would give it, and what goes with one it loses.
func nameAlloy(cmd *cobra.Command, cluster string, files entail.Plan) {
	if line := effects.AlloyRemoved(cluster, files.Alloy); line != "" {
		fmt.Fprintln(cmd.OutOrStdout(), line)
	}
	for _, line := range effects.Alloy(cluster, files.Alloy) {
		fmt.Fprintln(cmd.OutOrStdout(), "alloy: "+line)
	}
	if line := effects.Resent(files.Resent); line != "" {
		fmt.Fprintln(cmd.OutOrStdout(), line)
	}
	for _, line := range effects.Passwords(files.Passwords) {
		fmt.Fprintln(cmd.OutOrStdout(), "alloy: "+line)
	}
}

func printLines(cmd *cobra.Command, lines []string) {
	for _, line := range lines {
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
	if s.verbose {
		s.nameFiles(s.files.Changes)
	}
	if err := s.tell(clustersync.FileNotes(s.cluster, s.files, s.dns.Unstated())); err != nil {
		return err
	}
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
	if err := s.tell(clustersync.VersionNotes(facts)); err != nil {
		return err
	}
	if err := facts.Refusal(); err != nil {
		return err
	}
	var volumes clustersync.Volumes
	if s.files.RemovesTopoLVM {
		volumes = clustersync.GatherVolumes(ctx, s.env, s.topology, found.private)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var snapshot clustersync.Snapshot
	var kubernetes clustersync.Kubernetes
	if facts.Upgrades() {
		// A reader of the output that is gone must not end the command before talosctl does.
		broken := make(chan os.Signal, 1)
		signal.Notify(broken, syscall.SIGPIPE)
		defer signal.Stop(broken)
		if snapshot, err = upgradeSnapshot(s.cmd, s.env, s.topology); err != nil {
			return err
		}
		if kubernetes, err = newKubernetes(s.cmd, s.env, s.topology, found.private); err != nil {
			return err
		}
		kubernetes.Quiet = !s.verbose
		kubernetes.Checked = s.trace.Checked
	}
	plan, err := syncplan.New(clustersync.Sync(facts, clustersync.Changes{
		Snapshot: &snapshot, Kubernetes: kubernetes, DNS: found.dns, Files: s.files, Volumes: volumes,
		WriteFiles: func(ctx context.Context) error { return report.Overwrite(ctx, out, s.env, s.files) },
		VMs:        found.root, Machines: found.machines, PlanFile: found.planFile, Out: out, ErrOut: errOut, Upgraded: s.trace.Upgraded,
	}))
	if err != nil {
		return err
	}
	question, unchanged := "make these changes to "+s.cluster+"?", found.nothing
	if facts.Upgrades() {
		question = fmt.Sprintf("upgrade %s to Kubernetes %s?", s.cluster, s.topology.KubernetesVersion)
		if facts.DNS || facts.Files || facts.VMs {
			question = fmt.Sprintf("upgrade %s to Kubernetes %s and then make these changes?", s.cluster, s.topology.KubernetesVersion)
		}
		unchanged = fmt.Sprintf("%s: %s still runs Kubernetes %s", unchanged, s.cluster, facts.From())
	}
	return planrun.Run{
		Plan: plan, Subject: s.cluster, Nothing: fmt.Sprintf("%s matches its topology: %s", s.cluster, found.nothing),
		Question: question, Unchanged: unchanged, Trace: s.trace,
		Closing: func(ended syncplan.Results) []output.Part {
			return append(snapshot.Reminder(ended), clustersync.Closing(s.cluster, ended, ctx.Err() != nil)...)
		},
	}.Do(s.cmd)
}

// tell shows what a strategy says as soon as it is known, since what is read next is slow and can end the sync.
func (s sync) tell(notes syncplan.Part) error {
	plan, err := syncplan.New(notes)
	if err != nil {
		return err
	}
	return planrun.Run{Plan: plan}.Do(s.cmd)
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
	if err := s.tell(clustersync.DNSNotes(found.dns)); err != nil {
		return found, remove, err
	}
	if s.verbose {
		found.dns.PrintChanges(out)
	}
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
	if err := s.tell(clustersync.SnapshotNotes(s.cluster, s.files.Snapshots)); err != nil {
		return found, remove, err
	}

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
		if err := s.tell(clustersync.LockNotes(found.root.LockFile())); err != nil {
			return found, remove, err
		}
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

// nameFiles names the files that would change.
func (s sync) nameFiles(changes []entail.Change) {
	for _, c := range changes {
		fmt.Fprintf(s.cmd.OutOrStdout(), "would %s %s\n", c.Action, c.Path)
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
