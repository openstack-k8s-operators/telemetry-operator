# Common procedures for EDPM node alerts

The EDPM node runbooks link to the procedures on this page instead of repeating them.

EDPM node alerts are based on metrics from the `node_exporter` container that the
`telemetry` data plane service deploys on each EDPM node. Every EDPM node alert has
an `fqdn` label that identifies the affected node.

> **NOTE:** The commands assume that the current project is the control-plane
> namespace. Set it once before you start, for example `oc project openstack`.

## Identify the node and its role

1. Find the node set that contains the node. The node's `hostName` in the node set
   is usually the short hostname from the `fqdn` label:

    ```bash
    $ oc get openstackdataplanenodeset \
        -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{range .spec.nodes.*}{.hostName}{" "}{end}{"\n"}{end}' \
        | grep <short_hostname>
    ```

2. Check the services that run on the node to determine its role:

    ```bash
    $ oc get openstackdataplanenodeset <nodeset_name> -o jsonpath='{.spec.services}'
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
    $ oc get openstackdataplanenodeset <nodeset_name> \
        -o jsonpath='{.spec.nodeTemplate.ansibleSSHPrivateKeySecret}{"\n"}{.spec.nodeTemplate.ansible.ansibleUser}{"\n"}'
    ```

2. Extract the private key and connect to the node:

    ```bash
    $ (umask 077; oc get secret <secret_name> \
        -o jsonpath='{.data.ssh-privatekey}' | base64 -d > /tmp/edpm-key)
    $ ssh -i /tmp/edpm-key <ansible_user>@<node_address>
    ```

    Use the `ansibleHost` of the node in the node set, or the address part of the
    `instance` label of the alert (without the `:9100` port), as `<node_address>`.
    Delete `/tmp/edpm-key` when you finish.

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

To query the current value of a metric directly in Prometheus, use the
OpenStackClient pod:

```bash
$ oc rsh openstackclient openstack metric query \
    'up{job=~".*telemetry-node-exporter.*",fqdn="<fqdn>"}'
```

Use the same command with the PromQL query from the alert, for example
`up{job=~".*telemetry-node-exporter.*"} != 1`.

## Move workloads off a node

Before you perform disruptive maintenance on a node, such as a reboot or hardware
replacement, move the workloads that depend on it. The procedure depends on the role
of the node.

### Compute nodes

1. Prevent the scheduler from placing new instances on the node:

    ```bash
    $ oc rsh openstackclient openstack compute service set --disable \
        --disable-reason "<reason>" <fqdn> nova-compute
    ```

2. List the instances on the node:

    ```bash
    $ oc rsh openstackclient openstack server list --all-projects --host <fqdn>
    ```

3. Live migrate the instances to other Compute nodes as described in
   [Migrate instances between Compute nodes](https://docs.redhat.com/en/documentation/red_hat_openstack_services_on_openshift/18.0/configure-assembly_migrating_virtual_machine_instances_between_compute_nodes).
   If the node is down, live migration is not possible; evacuate the instances
   instead, as described in the same guide. If Instance HA is enabled, it evacuates
   instances from a failed Compute node automatically.

4. After the node is healthy again, re-enable the service:

    ```bash
    $ oc rsh openstackclient openstack compute service set --enable <fqdn> nova-compute
    ```

### Networker nodes

Networker nodes that are OVN gateway chassis carry north-south traffic for the
routers that are scheduled on them. OVN moves router gateway ports to the
next-priority gateway chassis when a chassis stops reporting. Before maintenance,
confirm that other gateway chassis are available:

```bash
$ oc exec ovsdbserver-sb-0 -- ovn-sbctl --no-leader-only show
$ oc exec ovsdbserver-nb-0 -- ovn-nbctl --no-leader-only list Gateway_Chassis
$ oc rsh openstackclient openstack network agent list --host <fqdn>
```

`--no-leader-only` lets the commands run against a follower pod; without it, a
follower fails with a cluster-leader error. The NB `Gateway_Chassis` listing shows
the gateway chassis and their priorities, which `ovn-sbctl show` does not.

If the node also runs `neutron-dhcp` or `ovn-bgp-agent`, check that the other
Networker nodes in the node set run the same services, so that DHCP and BGP route
advertisement continue during maintenance.

### Other nodes

For nodes with other roles, for example storage nodes, follow the maintenance
procedure of the service that runs on the node.
