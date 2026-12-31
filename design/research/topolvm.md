# TopoLVM: lvmd's volume groups and device classes, node placement, and storage classes

Gathered on 2026-11-20 for chart 17.3.1 (TopoLVM 0.42.1), read from a clone of the repo at that tag, and checked with `helm template`. **V** is read in the cited source, **I** is inference.

Base for the source links, B: https://github.com/topolvm/topolvm/blob/topolvm-chart-v17.3.1

## Version

- **Pinned chart:** 17.3.1, appVersion 0.42.1. V: B/charts/topolvm/Chart.yaml
- **Latest tag seen:** `topolvm-chart-v17.3.1`. V: https://github.com/topolvm/topolvm/releases/tag/topolvm-chart-v17.3.1

## A volume group that is missing

- **lvmd exits at startup** when a device class names a volume group the node doesn't have: it logs `volume group not found` and returns the error, so its pod crash-loops. V (code): B/cmd/lvmd/app/root.go#L83-L94
  - A missing thin pool does the same. V (code): B/cmd/lvmd/app/root.go#L96-L101
  - The lookup returns `ErrNotFound` on a name miss. V (code): B/internal/lvmd/command/lvm.go#L104-L111
- **A node whose lvmd never starts gets no capacity annotation at all.** I: lvmd never serves, so nothing reports for the node.
- **Zero device classes also fails** validation, so lvmd needs at least one. V (code): B/internal/lvmd/device_class_manager.go#L36-L41

## Default device class

- **`default: true` isn't required.** Validation fails only on two or more defaults, or on none at all of the classes. V (code): B/internal/lvmd/device_class_manager.go#L36-L41, #L100-L102
- **Without a default,** lvmd starts. A request that names no class is answered `NotFound`. V (code): B/internal/lvmd/device_class_manager.go#L144-L151 and B/internal/lvmd/vgservice.go#L70-L75
- **The annotation `capacity.topolvm.io/00default` is then 0,** so a StorageClass without `topolvm.io/device-class` has no capacity on any node. lvmd reports the default's free bytes only when a class has `default: true`, and the node plugin always writes the annotation. V (code): B/internal/lvmd/vgservice.go#L173-L175 and B/internal/runners/metrics_exporter.go#L255
- **A StorageClass that names its device class works without a default.** I: from the three lines above.
- **A StorageClass that names no device class takes each node's default** (checked on 2026-11-23):
  - `default: true` on a device class makes it the lvmd's default. V: B/docs/lvmd.md#L51
  - The controller reads the class's `topolvm.io/device-class` parameter, and an absent one is the empty name. For capacity it then reads the node's `capacity.topolvm.io/00default`. V (code): B/internal/driver/controller.go#L544 and B/internal/driver/internal/k8s/node_service.go#L39-L47
  - lvmd answers a request for the empty name with its default class. V (code): B/internal/lvmd/device_class_manager.go#L144-L151
  - So one class spans nodes whose default device classes differ, and a node with no default has capacity 0 for it. I: from the lines above. V: observed on a cluster, 2026-11-24: a class that names no device class had claims Bound on one node whose default is an NVMe disk and on another whose default is an SSD.

## Capacity and scheduling

- **The node plugin writes one annotation per device class,** `capacity.topolvm.io/<device-class>`, with the free bytes. V (code): B/internal/runners/metrics_exporter.go#L254-L264 and B/constants.go#L90-L94
- **A node without a class's annotation has capacity 0 for that class.** `GetCapacity` reads the annotation of the StorageClass's `topolvm.io/device-class` parameter on the node, and answers 0 when it is missing. V (code): B/internal/driver/controller.go#L544-L571
- **Kubernetes then leaves that node out** for a volume that waits for its first consumer. TopoLVM defers to Kubernetes for this. V: https://kubernetes.io/docs/concepts/storage/storage-capacity/#scheduling and B/docs/advanced-setup.md#L211-L220
- **The chart turns storage capacity tracking on.** V: B/charts/topolvm/values.yaml#L442-L444 and B/charts/topolvm/templates/controller/csidriver.yaml#L8-L9
- **The scheduler extender is off by default** (`scheduler.enabled: false`). V: B/charts/topolvm/values.yaml#L44-L46

## One lvmd per group of nodes

- **`lvmd.additionalConfigs`** is a list, default empty. Its entries must select non-overlapping nodes. V: B/charts/topolvm/values.yaml#L210-L219
- **Entry 0 is the base `lvmd` values,** entries 1 to n the additional ones. The templates iterate `concat (list .Values.lvmd) .Values.lvmd.additionalConfigs`. V (code): B/charts/topolvm/templates/lvmd/daemonset.yaml#L1-L5 and B/charts/topolvm/templates/lvmd/configmap.yaml#L1-L5
- **Each entry makes one DaemonSet and one ConfigMap,** both named `<fullname>-lvmd-<index>`, in list order. A new group that sorts before an existing one renumbers them: the old pods are replaced. V (code): B/charts/topolvm/templates/lvmd/daemonset.yaml#L9-L16 and B/charts/topolvm/templates/lvmd/configmap.yaml#L10-L18
- **An entry takes only its own `tolerations`, `nodeSelector` and `affinity`.** Everything else (image, env, volumes, resources) comes from the base `lvmd`, and the base's tolerations aren't inherited. V (code): B/charts/topolvm/templates/lvmd/daemonset.yaml#L136-L152
- **An entry's config takes `socketName`, `deviceClasses`, `lvcreateOptionClasses` and `additionalLVMDYamlContent`.** V (code): B/charts/topolvm/templates/_helpers.tpl#L74-L87
- **The base entry's `affinity` and `nodeSelector` apply to DaemonSet 0.** The chart doesn't keep it off nodes that other entries cover. V (code): B/charts/topolvm/templates/lvmd/daemonset.yaml#L142-L144 and B/charts/topolvm/values.yaml#L176-L182
- **Every lvmd uses the same socket path,** `/run/topolvm/lvmd.sock`, so one node plugin DaemonSet finds the lvmd of its node. V (code): B/charts/topolvm/values.yaml#L143 and #L290

## The node plugin's placement

- **`topolvm-node` is one DaemonSet,** placed only by `node.tolerations`, `node.nodeSelector` and `node.affinity`, all empty by default. V (code): B/charts/topolvm/templates/node/daemonset.yaml#L258-L266 and B/charts/topolvm/values.yaml#L352-L360
- **On a node with no lvmd it is likely to crash-loop.** It dials the socket lazily, and its metrics exporter returns an error when the watch on lvmd fails, which stops the manager. V (code): B/cmd/topolvm-node/app/run.go#L110-L119 and B/internal/runners/metrics_exporter.go#L193-L197
  - I: the pod exits. Read from source, not run.

## A class limited to some nodes

Checked 2026-12-03, at the same tag.

- **TopoLVM's topology key is `topology.topolvm.io/node`,** and each node reports its own name under it. V (code): B/constants.go (`GetTopologyNodeKey`) and B/internal/driver/node.go (`NodeGetInfo`)
- **The controller reads only the device class and the node from a request.** With a node in the request's topology it creates the volume there, and it checks capacity itself only when the request names no node. V (code): B/internal/driver/controller.go (`CreateVolume`, `findNodeHavingTopologyNodeKey`)
  - So two StorageClasses with the same `topolvm.io/device-class` differ only in what Kubernetes sends: a class's `allowedTopologies` on that key limits it to the listed nodes. I, from the above and https://kubernetes.io/docs/concepts/storage/storage-classes/#allowed-topologies
- **The chart runs csi-provisioner with `--feature-gates=Topology=true`,** and with `--enable-capacity` while storage capacity tracking is on, its default. V (code): B/charts/topolvm/templates/controller/deployment.yaml
- **A claim whose class has no capacity on an allowed node stays Pending with its pod:** Kubernetes considers only nodes with enough storage, for a class that waits for its first consumer and a driver that publishes capacity. V: https://kubernetes.io/docs/concepts/storage/storage-capacity/#scheduling
  - That csi-provisioner publishes capacity only for a class's allowed nodes was not read in its source. Seen live on a cluster.

## A Node that is deleted

Checked 2026-12-25, for chart 17.4.0 (TopoLVM 0.43.0) and Kubernetes v1.37.3. **L** is seen in runs that removed one of a cluster's two workers. N: https://github.com/topolvm/topolvm/blob/topolvm-chart-v17.4.0/internal/controller/node_controller.go

- **`topolvm-node` puts the finalizer `topolvm.io/node` on its Node.** V (code): https://github.com/topolvm/topolvm/blob/topolvm-chart-v17.4.0/internal/runners/metrics_exporter.go#L253. L.
- **On the Node's deletion the controller deletes claims without asking:** those whose `volume.kubernetes.io/selected-node` is the node and whose StorageClass has the provisioner `topolvm.io`, bound or not. V (code): N#L79-L128
  - It leaves a claim with no class, or whose class is gone. It doesn't read the claim's `storage-provisioner` annotation. V (code): N#L114-L120
- **Then it deletes the node's LogicalVolumes, and takes the finalizer off.** V (code): N#L130-L141 and N#L69-L74. L: the Node was gone within a second, with nothing left on it to delete.
- **Only the controller takes the finalizer off,** so without it the deletion hangs. I.
- **With the controller on the dead node the deletion waits for it.** L (2026-12-31, chart 17.4.0, Kubernetes v1.37.4): 321 s, until the pod was evicted after its 300 s and started on the other worker. The claims then went, and a StatefulSet's pod ran there within a minute. With the controller elsewhere it took under a second. I: with no other worker to run on, it does not end.
- **A node that comes back under its name with empty disks keeps its claims,** since its Node was never deleted. L: the pod stayed in `ContainerCreating` with `failed to find LV`, while every node and Kustomization was fine. That event showed up between five and ten minutes after the sync in one run; until then the last events were about the node starting. Deleting the claims and the pod started it at once on new volumes. The claims alone stay `Terminating` while the pod is there.
- **The chart can turn the clean-up off,** with `controller.nodeFinalize.skipped`. V: https://github.com/topolvm/topolvm/blob/topolvm-chart-v17.4.0/charts/topolvm/values.yaml#L471-L472
- **A claim made after a cordon doesn't choose the cordoned node,** for a class that waits for its first consumer. L: of two apps that preferred the node, the one made before the cordon got its volume there, the one made after it on the other node.
- **A deleted claim is held only by a pod that has a node.** V (code): https://github.com/kubernetes/kubernetes/blob/v1.37.3/pkg/controller/volume/pvcprotection/pvc_protection_controller.go#L457-L471. L: gone within a second while its pod was Pending; `Terminating` while its pod ran, with `kubectl` printing `deleted` before it hung.

## LVM's system directory on Talos

Checked 2026-12-24, for Talos v1.14.7 (LVM 2.03.44) and chart 17.4.0 (TopoLVM 0.43.0). **L** is seen on a one-node Talos VM with a data disk.

- **lvmd runs the node's `lvm`,** through `nsenter` into PID 1, with its own environment. V (code): https://github.com/topolvm/topolvm/blob/topolvm-chart-v17.4.0/internal/lvmd/command/lvm_command.go
- **TopoLVM's documentation advises `LVM_SYSTEM_DIR=/tmp`** where `/etc/lvm` is read-only, since `lvcreate` then fails with status 5. V: https://github.com/topolvm/topolvm/blob/topolvm-chart-v17.4.0/docs/advanced-setup.md. It comes from a report about Talos of 2022: https://github.com/topolvm/topolvm/issues/562
- **What fails there is the metadata archive,** which LVM writes before each change unless `lvm.conf` turns it off. V (code): https://github.com/lvmteam/lvm2/blob/v2_03_44/lib/format_text/archiver.c. L: `lvcreate` with `backup{archive=1 backup=1}` exits 5, and without it succeeds.
- **Talos turns the backup and the archive off** in its `/etc/lvm/lvm.conf`, since June 2023. V: https://github.com/siderolabs/talos/blob/v1.14.7/hack/lvm.conf and https://github.com/siderolabs/talos/pull/7411. L: read on the node.
- **Nothing else needs the folder writable:** the devices file is off, and locks are in `/run/lock/lvm`. L: `lvm config --type full`, and volumes made and removed.
- **With `LVM_SYSTEM_DIR=/tmp`** each volume made or removed adds files to the node's `/tmp/archive`, on a 64 MiB tmpfs. Once it is full, lvmd logs `exit status 5` for each create and each remove. Without the variable both work while `/tmp` is still full. L.
- **When lvmd restarts,** the old pod takes its whole 30 seconds to stop, and the node plugin exits with it and restarts. A mounted volume keeps working. Creates and deletes asked for meanwhile fail, and csi-provisioner retries them, at most 5 minutes apart by its default. L.

## Storage classes

- **The chart's default** is one class named `topolvm-provisioner`, not the default class. V: B/charts/topolvm/values.yaml#L704-L725
- **`storageClasses: []` creates none.** V: `helm template` of chart 17.3.1 with that value, 2026-11-20
- **Names the chart renders:** the `csi.storage.k8s.io/fstype` parameter, and `topolvm.io/device-class` under `additionalParameters`. The provisioner is `topolvm.io` while `useLegacy` is false. V (code): B/charts/topolvm/templates/storageclass.yaml and B/charts/topolvm/values.yaml#L722-L723
- **A StorageClass's `parameters` can't change** once it exists. V: https://kubernetes.io/docs/concepts/storage/storage-classes/#parameters
  - So a class whose device class changes is deleted and created again. Bound volumes aren't touched. I.

## Charts that leave the class out

- **The zot chart renders no `storageClassName` when none is set.** V: `helm template` of zot chart 0.1.134, 2026-11-20
  - BuildKit's StatefulSet is a plain manifest in this repo.
  - So these claims take the cluster's default class.
