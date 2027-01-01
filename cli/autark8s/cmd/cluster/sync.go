// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/runtimedir"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

func syncCommand() *cobra.Command {
	var check, filesOnly bool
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
			"Then shows what would change in them, the cluster's DNS, and OpenTofu's plan for the cluster's VMs.\n\n" +
			"The DNS is what `dns` in `autark8s.yaml` and in the cluster's topology file state: the cluster's infra zone `<cluster>.<dns.infra.zone>` with its delegation and the record of `api_hostname`, the app zones in its `dns.app_zones`, and the grants of its `dns.writers`. " +
			"The zone of the domain, `dns.infra.zone`, is made at `dns.infra.provider` and delegated from `dns.infra.parent` first, when that is set and the provider's driver can make zones; otherwise it is yours to make, and sync stops before it changes anything while it is missing. " +
			"Each provider's driver, `autark8s-dns-<driver>`, makes them with the credentials of `dns.providers.<name>.credentials`, decrypted into memory. " +
			"It writes a TXT marker beside each record it makes, marks an existing unmarked record whose values match what the cluster wants, and changes or deletes only the records its markers say are the cluster's. It never deletes a zone, and it refuses an OpenTofu plan that deletes a DNS resource it didn't make; apply that by hand with `autark8s cluster tofu <cluster> -- apply`. " +
			"Where a driver lacks a capability, the dry run says what it does in its place. The DNS is made after an upgrade, and before the files are written and the plan applied.\n\n" +
			"A `dns.tf` in the cluster's OpenTofu root cannot be used alongside `dns.infra.provider`: `cluster sync` refuses before decrypting credentials, changing DNS, writing files, or running OpenTofu, and names the `v0.2` migration runbook and the manual `state rm` step. Without `dns.infra.provider`, a cluster's own `dns.tf` and its OpenTofu state stay untouched.\n\n" +
			"In a terminal it asks before it changes anything; elsewhere it changes nothing without `--apply`. Where it would upgrade, though, `talosctl`'s dry run comes before the question: with or without `--apply`, and whatever you answer, it pulls the new images onto every node and applies each control plane's machine config again. " +
			"It upgrades Kubernetes where it must, then writes the files and applies the plan it showed; the files stay written when the apply fails. Commit and push them, and Flux applies them.\n\n" +
			"When the last data disk goes, TopoLVM goes with it. The dry run names that, and lists the TopoLVM volumes the cluster still holds when it can read them. " +
			"It names it too when trust-manager comes or goes.\n\n" +
			"Sync also upgrades Kubernetes. On every run of a cluster that exists it reads from each node's machine config which version it names, a node the plan makes aside. Where only the upgrade keeps the cluster from `kubernetes_version`, because the plan gives no node the version or changes a node's config while one is a minor behind, sync upgrades first, as `autark8s cluster upgrade <cluster>` does, with `talosctl`'s dry run, checks and listing, and then applies the plan it showed. " +
			"It asks one question for both, and `--apply` does both without asking. A plan with nothing to apply upgrades too. When the upgrade fails or is interrupted, nothing of the plan is applied, and sync says how to carry on: with `autark8s cluster upgrade <cluster>`, then another sync. When the dry run fails and the plan also changes a machine config, it says how to apply a fix that is among those changes: with `kubernetes_version` set back first. " +
			"It starts no upgrade beside a lost node or without etcd's quorum, never runs an upgrade to an older version and skips no minor. " +
			"Where it does not upgrade, it refuses a plan that breaks Kubernetes's version skew policy, and one that makes and changes no node while a node is newer than the file, and says the way on. Within a minor it refuses no change of a node, and says which nodes the plan also moves to the file's version. A node that does not answer within 20 seconds is named and not checked; with none answering, sync says so, and neither refuses nor upgrades.\n\n" +
			"A data disk or a node you remove from the topology loses its volumes when the plan is applied. Before it asks, the command lists each volume the plan deletes or replaces.\n\n" +
			"`--check` and `--files-only` run no OpenTofu and need no cluster, so the `repo` role can use them. They leave `kubernetes-ca.crt` as it is, and make no DNS. " +
			"Both ask the DNS providers' drivers, without their credentials, so the drivers must be installed; `--check` refuses DNS that needs a capability a driver lacks. " +
			"`--check` needs no age key, so it does not see an ingest's list that is behind. `--files-only` needs one only to add a provider's key to TSIG files that exist, to copy one TSIG file's key into the other, or to fill in a credential file with empty values; without one it leaves the ingest's list to an admin's `autark8s cluster sync <ingest>`, and says so when it made a password.",
		Example:           "  autark8s cluster sync ci\n  autark8s cluster sync ci --apply\n  autark8s cluster sync ci --check",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE: func(cmd *cobra.Command, args []string) error {
			cluster, err := clusterName(cmd, args)
			if err != nil {
				return err
			}
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			p := model.Open(root)
			used, err := resolve(p, cluster)
			if err != nil {
				return err
			}
			env, err := tool.For(root)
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
			s := sync{cmd: cmd, env: env, cluster: cluster, topology: used.Cluster, files: files, dns: c}
			return s.run()
		},
	}
	interact.AddApply(cmd)
	cmd.Flags().BoolVar(&check, "check", false, "only check the rendered files: name each that doesn't match the topology, and exit 1 when one doesn't")
	cmd.Flags().BoolVar(&filesOnly, "files-only", false, "only write the rendered files, without asking")
	cmd.MarkFlagsMutuallyExclusive("check", "files-only", "apply")
	return cmd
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
		nameRemoval(cmd, cluster)
		fmt.Fprintln(cmd.OutOrStdout(), "  "+volumesWarning)
	}
	nameTrustRoots(cmd, cluster, files.TrustRoots)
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
func nameRemoval(cmd *cobra.Command, cluster string) {
	fmt.Fprintf(cmd.OutOrStdout(), "this removes TopoLVM from %s: its storage classes and its node pods\n", cluster)
	fmt.Fprintln(cmd.OutOrStdout(), "  remove your own patches of its storage classes too, such as the one that makes a class the default")
}

// nameTrustRoots says that the files add the trusted roots' part to the cluster, or take it out.
func nameTrustRoots(cmd *cobra.Command, cluster string, action entail.Action) {
	switch action {
	case entail.Create:
		fmt.Fprintf(cmd.OutOrStdout(), "this adds trust-manager to %s, with a bundle of the public roots and the project's in every namespace\n", cluster)
	case entail.Remove:
		fmt.Fprintf(cmd.OutOrStdout(), "this removes trust-manager and its bundle from %s, and the platform's patches that read it from the controllers and apps layers\n", cluster)
		fmt.Fprintln(cmd.OutOrStdout(), "  "+bundleWarning)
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
}

func (s sync) run() error {
	ctx, out := s.cmd.Context(), s.cmd.OutOrStdout()
	nameRetention(s.cmd, s.files)
	for _, c := range s.files.Changes {
		fmt.Fprintf(out, "would %s %s\n", c.Action, c.Path)
	}
	nameUnwritten(s.cmd, s.cluster, s.files)
	nameUnstated(s.cmd, s.cluster, s.files, s.dns.Unstated())
	nameStack(s.cmd, s.files)
	nameAlloy(s.cmd, s.cluster, s.files)
	nameTenants(s.cmd, s.files)
	// This run needs an admin's key, so a list it does not open is worth a line.
	if p := s.files.Passwords; len(p.Made) == 0 && len(p.Unopened) > 0 && (p.NoList || slices.Contains(p.Unopened, p.List)) {
		fmt.Fprintln(out, "alloy: "+report.NotCompared(p))
	}
	dnsPlan, err := s.planDNS()
	if err != nil {
		return s.withoutPlan(err)
	}
	dnsPlan.Print(out)
	ca, err := access.KubernetesCA(ctx, s.env, s.cluster)
	if err != nil {
		return s.withoutPlan(err)
	}
	shown := len(s.files.Changes)
	if err := s.files.WithCA(access.CAFile(s.cluster), ca); err != nil {
		return err
	}
	for _, c := range s.files.Changes[shown:] {
		fmt.Fprintf(out, "would %s %s\n", c.Action, c.Path)
	}
	if s.files.RemovesTopoLVM {
		nameRemoval(s.cmd, s.cluster)
	}
	nameTrustRoots(s.cmd, s.cluster, s.files.TrustRoots)
	nameSnapshots(s.cmd, s.cluster, s.files.Snapshots, false)

	root, err := tofu.OpenCluster(ctx, s.env, s.cluster)
	if err != nil {
		return s.withoutPlan(err)
	}
	lockChanged, err := root.Init(ctx)
	if err != nil {
		return s.withoutPlan(err)
	}
	nothing := "nothing changed"
	if lockChanged {
		fmt.Fprintf(out, "changed %s: commit it\n", root.LockFile())
		nothing = "nothing else changed"
	}
	private, remove, err := runtimedir.Private(ctx, s.env, s.cluster)
	if err != nil {
		return s.withoutPlan(err)
	}
	defer remove()
	if s.files.RemovesTopoLVM {
		s.nameVolumes(ctx, private)
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}

	planFile := filepath.Join(private, "plan")
	vmChanges, plan, err := s.plan(ctx, root, private)
	if err != nil {
		return s.withoutPlan(err)
	}
	planned := plannedNodes(plan.Machines())
	skew, err := s.holdSkew(ctx, private, s.topology, plan.Machines().NewCluster, planned)
	if err != nil {
		return err
	}
	s.nameDeleted(plan.DeletedVolumes())
	changes := vmChanges || len(s.files.Changes) > 0 || !dnsPlan.Empty()
	apply := func() error {
		return s.apply(ctx, root, planFile, vmChanges, dnsPlan)
	}
	if skew.Upgrades() {
		return s.upgradeFirst(ctx, private, s.topology, skew, nothing, changes, apply)
	}
	if !changes {
		fmt.Fprintf(out, "%s matches its topology: %s\n", s.cluster, nothing)
		return nil
	}

	yes, err := interact.New(s.cmd).Confirm("make these changes to "+s.cluster+"?", nothing)
	if err != nil {
		return err
	}
	if !yes {
		return nil
	}
	return apply()
}

// apply makes the plan's changes: the DNS, the files, then OpenTofu's.
func (s sync) apply(ctx context.Context, root tofu.Root, planFile string, vmChanges bool, dnsPlan dns.Plan) error {
	out, errOut := s.cmd.OutOrStdout(), s.cmd.ErrOrStderr()
	if err := s.files.Check(); err != nil {
		return err
	}
	if err := dnsPlan.Apply(ctx, out); err != nil {
		return err
	}
	if err := write(s.cmd, s.env, s.files); err != nil {
		return err
	}
	if len(s.files.Changes) > 0 {
		defer fmt.Fprintln(out, "commit and push these files: Flux applies them")
	}
	if !vmChanges {
		return nil
	}
	root, err := root.WithCertificate(ctx)
	if err != nil {
		return err
	}
	return root.Apply(ctx, planFile, out, errOut)
}

// upgradeFirst upgrades the cluster's Kubernetes, as cluster upgrade does but with sync's one question, and then makes the
// plan's changes; a plan with no change is the upgrade alone.
func (s sync) upgradeFirst(ctx context.Context, private string, cluster topology.Cluster, skew upgrade.Skew, nothing string, changes bool, apply func() error) error {
	out := s.cmd.OutOrStdout()
	// A reader of the output that is gone must not end the command before talosctl does.
	broken := make(chan os.Signal, 1)
	signal.Notify(broken, syscall.SIGPIPE)
	defer signal.Stop(broken)

	u, err := newKubernetes(s.cmd, s.env, cluster, private)
	if err != nil {
		return err
	}
	version := cluster.KubernetesVersion
	first, then, question := "", "", fmt.Sprintf("upgrade %s to Kubernetes %s?", s.cluster, version)
	// none ends what is said of a run that stops, where the plan has changes to leave.
	none := ""
	if changes {
		first, then, none = " first", ", and then make this plan's changes", ", and none of the plan's changes are made"
		question = fmt.Sprintf("upgrade %s to Kubernetes %s and then make these changes?", s.cluster, version)
	}
	u.Kept = "no version changed" + none
	u.FailedDry = skew.HeldFix()
	// The upgrade command visits every node whatever the machine configs name, so it is the way on after any stop.
	wayOn := fmt.Sprintf("`autark8s cluster upgrade %s`, then `autark8s cluster sync %s`", s.cluster, s.cluster)
	u.Again = "Run " + wayOn
	if changes {
		u.Again = "none of the plan's changes are made. " + u.Again
	}

	fmt.Fprintf(out, "would upgrade %s from Kubernetes %s to %s%s, one component and one node at a time%s\n", s.cluster, skew.From(), skew.File, first, then)
	found, err := u.Preview(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.nameUnfiled(found)
		}
		return err
	}
	yes, err := interact.New(s.cmd).Confirm(question, fmt.Sprintf("%s: %s still runs Kubernetes %s", nothing, s.cluster, skew.From()))
	if err != nil || !yes {
		return err
	}
	if err := s.files.Check(); err != nil {
		return err
	}
	if err := u.Run(ctx); err != nil {
		return err
	}
	behind := u.LeftBehind(ctx)
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("%w: %s is upgraded to Kubernetes %s%s", ctx.Err(), s.cluster, version, none)
	case behind:
		return fmt.Errorf("%s is not on Kubernetes %s on every node%s: run %s", s.cluster, version, none, wayOn)
	}
	if !changes {
		fmt.Fprintf(out, "upgraded %s to Kubernetes %s\n", s.cluster, version)
		return nil
	}
	fmt.Fprintf(out, "upgraded %s to Kubernetes %s: now the plan's changes\n", s.cluster, version)
	if err := apply(); err != nil {
		fmt.Fprintf(s.cmd.ErrOrStderr(), "%s runs Kubernetes %s, but this plan was not applied in full: run `autark8s cluster sync %s` again, which shows a new one\n", s.cluster, version, s.cluster)
		return err
	}
	return nil
}

// plannedNodes is what the plan does to the nodes, as the version skew policy reads it.
func plannedNodes(m tofu.Machines) upgrade.Planned {
	return upgrade.Planned{Made: m.Made, Added: m.Added, Changed: m.Changed, Lost: m.Lost}
}

// nameUnfiled names each node that Kubernetes lists and the cluster's file does not, which an upgrade waits for.
func (s sync) nameUnfiled(found upgrade.State) {
	for _, n := range found.Nodes {
		if n.Unfiled {
			fmt.Fprintf(s.cmd.ErrOrStderr(), "%s is not in the cluster's file, but Kubernetes still lists it. If it is gone for good, run `kubectl delete node %s`, then sync again\n", n.Name, n.Name)
		}
	}
}

// plan makes OpenTofu's plan in private, says whether it has changes and reads them. It refuses a plan that deletes DNS.
func (s sync) plan(ctx context.Context, root tofu.Root, private string) (bool, tofu.Plan, error) {
	planFile := filepath.Join(private, "plan")
	root, err := root.WithCertificate(ctx)
	if err != nil {
		return false, tofu.Plan{}, err
	}
	changes, err := root.Plan(ctx, planFile, s.cmd.OutOrStdout(), s.cmd.ErrOrStderr())
	if err != nil || !changes {
		return false, tofu.Plan{}, err
	}
	plan, err := root.ReadPlan(ctx, planFile)
	if err != nil {
		return false, tofu.Plan{}, err
	}
	if err := s.refuseDNSDeletion(plan.DeletedDNS()); err != nil {
		return false, tofu.Plan{}, err
	}
	return true, plan, nil
}

// holdSkew reads the versions a cluster that exists runs, names what the plan does to them, and refuses a plan the version
// skew policy does not allow and no upgrade would.
func (s sync) holdSkew(ctx context.Context, private string, cluster topology.Cluster, newCluster bool, planned upgrade.Planned) (upgrade.Skew, error) {
	none := upgrade.Skew{}
	if newCluster {
		return none, nil
	}
	certificate, err := access.Mint(ctx, s.env, s.cluster, access.AdminRole, 1)
	if err != nil {
		return none, err
	}
	talosconfig, err := certificate.Talosconfig(cluster, private)
	if err != nil {
		return none, err
	}
	skew := upgrade.ReadSkew(ctx, s.env, talosconfig, cluster, planned)
	if ctx.Err() != nil {
		return none, ctx.Err()
	}
	for _, line := range skew.Lines() {
		fmt.Fprintln(s.cmd.ErrOrStderr(), line)
	}
	return skew, skew.Refusal()
}

// planDNS lists what the cluster's DNS providers hold and what would change; a cluster with no DNS has an empty plan.
func (s sync) planDNS() (dns.Plan, error) {
	if !s.dns.Stated() {
		return dns.Plan{}, nil
	}
	plan, err := s.dns.Plan(s.cmd.Context(), s.env)
	if err != nil {
		return plan, err
	}
	if !s.dns.MakesInfra() {
		if rel, ok := tofu.DNSFileRel(s.env.Root(), s.cluster); ok {
			plan = plan.HeldBy(rel)
		}
	}
	return plan, nil
}

// refuseDNSDeletion refuses a plan that deletes DNS autark8s didn't make, naming each resource and the way through.
func (s sync) refuseDNSDeletion(deleted []tofu.DeletedDNS) error {
	if len(deleted) == 0 {
		return nil
	}
	var named []string
	for _, d := range deleted {
		if d.Zone != "" {
			named = append(named, d.Address+" on "+d.Zone)
		} else {
			named = append(named, d.Address)
		}
	}
	return fmt.Errorf("the plan deletes DNS autark8s doesn't own: %s; if you mean it, apply it by hand with `autark8s cluster tofu %s -- apply`", strings.Join(named, ", "), s.cluster)
}

// nameDeleted lists the volumes the plan deletes, those it replaces apart, with what happens to the data on them.
func (s sync) nameDeleted(deleted []tofu.DeletedVolume) {
	out := s.cmd.OutOrStdout()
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

// withoutPlan is the error of a run that ends before it has a plan; it says how to write the files all the same.
func (s sync) withoutPlan(err error) error {
	if len(s.files.Changes) > 0 && s.cmd.Context().Err() == nil {
		fmt.Fprintf(s.cmd.ErrOrStderr(), "the files are not written: `autark8s cluster sync %s --files-only` writes them without OpenTofu\n", s.cluster)
	}
	return err
}

// answerLimit is how long the cluster has for each answer about its volumes.
var answerLimit = 20 * time.Second

// nameVolumes lists the cluster's TopoLVM volumes with a warning, or says why it can't.
func (s sync) nameVolumes(ctx context.Context, private string) {
	out := s.cmd.OutOrStdout()
	volumes, err := s.volumes(ctx, private)
	switch {
	case ctx.Err() != nil:
	case err != nil:
		fmt.Fprintf(out, "  could not list %s's TopoLVM volumes: %v\n  %s\n", s.cluster, err, volumesWarning)
	case len(volumes) > 0:
		fmt.Fprintf(out, "  %s holds TopoLVM volumes:\n    %s\n  %s\n", s.cluster, strings.Join(volumes, "\n    "), volumesWarning)
	}
}

// volumes are the cluster's TopoLVM volumes, each with its node.
func (s sync) volumes(ctx context.Context, private string) ([]string, error) {
	kubeconfig, err := access.Kubeconfig(ctx, s.env, s.topology, private, access.Once(answerLimit))
	if err != nil {
		return nil, err
	}
	get := func(args ...string) ([]byte, error) {
		limited, cancel := context.WithTimeout(ctx, answerLimit)
		defer cancel()
		return s.env.Output(limited, nil, "kubectl", append([]string{"--kubeconfig", kubeconfig, "get"}, args...)...)
	}
	const kind = "logicalvolumes.topolvm.io"
	crd, err := get("crd", kind, "--ignore-not-found", "-o", "name")
	if err != nil || strings.TrimSpace(string(crd)) == "" {
		return nil, err
	}
	raw, err := get(kind, "-o", "json")
	if err != nil {
		return nil, err
	}
	var list struct {
		Items *[]struct {
			Metadata struct{ Name string }
			Spec     struct{ NodeName string }
		}
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("kubectl get %s: %w", kind, err)
	}
	if list.Items == nil {
		return nil, fmt.Errorf("kubectl get %s: no list in its answer", kind)
	}
	var volumes []string
	for _, v := range *list.Items {
		volumes = append(volumes, v.Metadata.Name+" on "+v.Spec.NodeName)
	}
	return volumes, nil
}
