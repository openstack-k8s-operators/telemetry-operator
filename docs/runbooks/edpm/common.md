# Common procedures for EDPM node alerts

The EDPM node runbooks link to the procedures on this page instead of repeating them.

EDPM node alerts are based on metrics from the `node_exporter` container that the
`telemetry` data plane service deploys on each EDPM node. Every EDPM node alert has
an `fqdn` label that identifies the affected node.

> **NOTE:** Replace `<namespace>` with the control-plane namespace
> (the default is `openstack`).

## Which nodes are monitored

Prometheus only scrapes the EDPM nodes that belong to an `OpenStackDataPlaneNodeSet`
whose `services` list includes `telemetry`. Nodes in other node sets, for example
Networker node sets that do not include the `telemetry` service, do not report node
metrics and none of the EDPM node alerts can fire for them.

To list the node sets that include the `telemetry` service:

```bash
$ oc get openstackdataplanenodeset -n <namespace> \
    -o jsonpath='{range .items[*]}{.metadata.name}{": "}{.spec.services}{"\n"}{end}'
```

The `fqdn` label is the full `canonical_hostname` of the node in the node set inventory
(for example, `compute-wjyqii1z-0.ctlplane.example.com`). Use this full value for
`openstack ... --host`; the short hostname (for example, `compute-wjyqii1z-0`) is only
for locating the node in the node set. If the label is empty, the node has no valid
canonical hostname; use the `instance` label, which contains the IP address and port
that Prometheus scrapes (`<address>:9100`), to identify the node, and get the canonical
hostname from the node set for the OpenStack CLI.

## Identify the node and its role

1. Find the node set that contains the node. The node's `hostName` in the node set
   is usually the short hostname from the `fqdn` label; the map key is usually
   `edpm-<hostName>`. The short name is only for locating the node set; use the
   full `fqdn` for `--host`:

    ```bash
    $ oc get openstackdataplanenodeset -n <namespace> \
        -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{range .spec.nodes.*}{.hostName}{" "}{end}{"\n"}{end}' \
        | grep <short_hostname>
    ```

2. Check the services that run on the node to determine its role:

    ```bash
    $ oc get openstackdataplanenodeset <nodeset_name> -n <namespace> \
        -o jsonpath='{.spec.services}'
    ```

    | Services in the node set | Role | What depends on the node |
    |--------------------------|------|--------------------------|
    | `nova`, `libvirt` | Compute | Instances running on the node |
    | `ovn` with `edpm_enable_chassis_gw: true`, `neutron-dhcp`, `frr`, `ovn-bgp-agent` | Networker | North-south traffic for routers that use the node as a gateway chassis, DHCP, BGP routes |
    | Other combinations | Other, for example Object Storage or hyperconverged storage | The services listed |

    A node can have more than one role, for example a Compute node that is also an
    OVN gateway chassis.

## Access the node

Connect to EDPM nodes with SSH, using the user and private key that Ansible uses to
manage the node set.

1. Find the SSH key secret and the user for the node set. The user is usually
   `cloud-admin`, the user in the RHOSO deployment examples. A node can override the
   node set user in `spec.nodes.<node_name>.ansible.ansibleUser`:

    ```bash
    $ oc get openstackdataplanenodeset <nodeset_name> -n <namespace> \
        -o jsonpath='{.spec.nodeTemplate.ansibleSSHPrivateKeySecret}{"\n"}{.spec.nodeTemplate.ansible.ansibleUser}{"\n"}'
    ```

2. Extract the private key and connect to the node:

    ```bash
    $ (umask 077; oc get secret <secret_name> -n <namespace> \
        -o jsonpath='{.data.ssh-privatekey}' | base64 -d > /tmp/edpm-key)
    $ chmod 600 /tmp/edpm-key
    $ ssh -i /tmp/edpm-key <ansible_user>@<node_address>
    ```

    Use the `ansibleHost` of the node in the node set, or the address part of the
    `instance` label of the alert (without the `:9100` port), as `<node_address>`.
    Delete `/tmp/edpm-key` when you finish.

3. Most diagnostic commands on the node need root privileges. Run them with `sudo`.

## Check the node exporter

The node exporter runs as the `node_exporter` Podman container, managed by the
`edpm_node_exporter.service` systemd unit. It listens on port `9100` of the
control plane network address of the node.

```bash
$ sudo systemctl status edpm_node_exporter.service
$ sudo podman ps -a --filter name=node_exporter
$ sudo podman logs --tail 100 node_exporter
$ sudo journalctl -u edpm_node_exporter.service --since "1 hour ago"
```

The container is privileged and reads the host through `/rootfs` (mounted from `/`),
including `/proc` and `/sys`, so the metrics describe the host, not the container.

To check the scrape target from the control plane, inspect the Prometheus scrape
configurations that telemetry-operator generates. Both configurations exist; only
the one that matches the node set's TLS setting (`telemetry-node-exporter-tls` when
TLS is enabled, `telemetry-node-exporter` otherwise) has targets. An empty
`staticConfigs` in `telemetry-node-exporter` is expected on a TLS-enabled node set:

```bash
$ oc get scrapeconfig -n <namespace> telemetry-node-exporter-tls -o yaml
$ oc get scrapeconfig -n <namespace> telemetry-node-exporter -o yaml
```

To query the current value of a metric directly in Prometheus, use the
OpenStackClient pod:

```bash
$ oc exec -n <namespace> openstackclient -- \
    openstack metric query \
    'up{job=~".*telemetry-node-exporter.*",fqdn="<fqdn>"}'
```

Use the same command with the PromQL query from the alert, for example
`up{job=~".*telemetry-node-exporter.*"} != 1`.

## Move workloads off a node

Before you perform disruptive maintenance on a node, such as a reboot or hardware
replacement, move the workloads that depend on it. The procedure depends on the role
of the node.

### Compute nodes

Access the OpenStackClient pod as described in
[Access the cloud](https://docs.redhat.com/en/documentation/red_hat_openstack_services_on_openshift/18.0/install-assembly_accessing_the_rhoso_cloud):

```bash
$ oc rsh -n <namespace> openstackclient
```

1. Prevent the scheduler from placing new instances on the node:

    ```bash
    $ openstack compute service set --disable \
        --disable-reason "<reason>" <fqdn> nova-compute
    ```

    Use the full `fqdn` label for `<fqdn>` (for example,
    `compute-0.example.com`); the short hostname does not
    match the Nova host.

2. List the instances on the node:

    ```bash
    $ openstack server list --all-projects --host <fqdn>
    ```

3. Live migrate the instances to other Compute nodes as described in
   [Migrate instances between Compute nodes](https://docs.redhat.com/en/documentation/red_hat_openstack_services_on_openshift/18.0/configure-assembly_migrating_virtual_machine_instances_between_compute_nodes).
   If the node is down, live migration is not possible; evacuate the instances
   instead, as described in the same guide. If Instance HA is enabled, it evacuates
   instances from a failed Compute node automatically.

4. After the node is healthy again, re-enable the service:

    ```bash
    $ openstack compute service set --enable <fqdn> nova-compute
    ```

### Networker nodes

Networker nodes that are OVN gateway chassis carry north-south traffic for the
routers that are scheduled on them. OVN moves router gateway ports to the
next-priority gateway chassis when a chassis stops reporting. Before maintenance,
confirm that other gateway chassis are available:

```bash
$ oc exec -n <namespace> ovsdbserver-sb-0 -- ovn-sbctl --no-leader-only show
$ oc exec -n <namespace> ovsdbserver-nb-0 -- ovn-nbctl --no-leader-only list Gateway_Chassis
$ oc rsh -n <namespace> openstackclient openstack network agent list --host <fqdn>
```

`--no-leader-only` lets the SB command run against a follower pod; without it, a
follower fails with a cluster-leader error. The NB `Gateway_Chassis` listing shows
the gateway chassis and their priorities, which `ovn-sbctl show` does not.

If the node also runs `neutron-dhcp` or `ovn-bgp-agent`, check that the other
Networker nodes in the node set run the same services, so that DHCP and BGP route
advertisement continue during maintenance.

### Other nodes

For nodes with other roles, for example storage nodes, follow the maintenance
procedure of the service that runs on the node.
