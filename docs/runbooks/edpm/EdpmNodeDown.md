# EdpmNodeDown

For procedures shared by all EDPM node alerts, such as accessing a node or moving
workloads off it, see [Common procedures for EDPM node alerts](common.md).

> **NOTE:** Replace `<namespace>` with the control-plane namespace (the default is
> `openstack`).

## Meaning

Prometheus cannot scrape the node exporter on the EDPM node identified by the `fqdn`
label. The alert has two severities:

| Severity | Condition |
|----------|-----------|
| `warning` | The most recent scrape of the node exporter failed. |
| `critical` | Scrapes of the node exporter have failed for at least 60 seconds. |

This alert does not tell you whether the node itself is down. The same condition
occurs when the node is down or rebooting, when the network between the control plane
and the node is broken, or when only the node exporter has stopped or is rejecting
the scrape, for example because of an expired TLS certificate.

The alert only matches the `telemetry-node-exporter-tls` scrape job, so it only fires
for node sets with TLS enabled. The Prometheus `job` label is
`scrapeConfig/<namespace>/telemetry-node-exporter-tls`; the `=~` matcher in the alert
accounts for the prefix.

## Impact

The impact depends on the cause:

* **Node down or unreachable:** every service on the node is affected. On a Compute
  node, its instances are unreachable or stopped. On a Networker node that is an OVN
  gateway chassis, routers fail over to another gateway chassis, and north-south
  traffic is interrupted until failover completes or, if there is no other gateway
  chassis, until the node recovers.
* **Only the node exporter failed:** workloads are not affected, but monitoring of
  the node is lost. None of the other EDPM node alerts, such as disk, memory, or
  network alerts, can fire for this node until the node exporter recovers.

## Diagnosis

1. Check whether the alert fires for one node or for many. Run this query from the
   OpenStackClient pod as described in
   [Check the node exporter](common.md#check-the-node-exporter):

    ```bash
    $ oc exec -n <namespace> openstackclient -- \
        openstack metric query 'up{job=~".*telemetry-node-exporter.*"} != 1'
    ```

    If many nodes are down at once, suspect a shared cause first: a network
    outage between the control plane and the data plane, a rack power failure, or a
    control plane problem. The scrape uses mutual TLS; an expired or rotated
    Prometheus client certificate fails every node at once. Check the client
    certificate and the scrape TLS configuration:

    ```bash
    $ oc get secret cert-metric-storage-prometheus-client -n <namespace>
    $ oc get scrapeconfig -n <namespace> telemetry-node-exporter-tls -o yaml
    ```

    If the nodes of one node set are affected, check the node set status:

    ```bash
    $ oc get openstackdataplanenodeset -n <namespace>
    ```

2. Check whether the node is up from the OpenStack point of view. Access the
   OpenStackClient pod as described in
   [Move workloads off a node](common.md#compute-nodes), then run:

    ```bash
    $ openstack compute service list --host <fqdn>
    $ openstack network agent list --host <fqdn>
    ```

    Use the full `fqdn` label for `<fqdn>` (for example,
    `compute-0.example.com`); the short hostname does not
    match the Nova or network-agent host.

    If the `nova-compute` service and the network agents are `up`, the node is
    running and the problem is limited to the node exporter or to the scrape path.
    If they are `down`, the node itself is likely down or unreachable. On a Networker
    node, only the network agents are listed.

3. Check whether the node responds on the network. The `instance` label of the
   alert contains the address and port that Prometheus scrapes. Use the address
   part (without `:9100`). From a host on the control plane network, run:

    ```bash
    $ ping -c 3 <node_address>
    $ curl -sk -o /dev/null -w '%{http_code}\n' https://<node_address>:9100/metrics
    $ echo "curl exit=$?"
    ```

    The OpenStackClient pod includes `ping` and `curl` and can reach the ctlplane.
    With TLS enabled, the node exporter requires a client certificate. A `curl`
    exit status of `56` (TLS handshake error / certificate required) shows that the
    exporter is listening; exit `7` or `28` (connection refused / timeout) shows
    that it is not reachable. The HTTP code is `000` in both cases. A `400` response
    only appears when plain HTTP is sent to the TLS port (`http://...:9100`).

4. If the node is reachable, [access the node](common.md#access-the-node) and
   [check the node exporter](common.md#check-the-node-exporter). Look for a stopped
   or restarting container, errors in the container logs, and TLS errors such as
   an expired or missing certificate.

    Check the certificate that the node exporter serves:

    ```bash
    $ sudo openssl x509 -noout -subject -enddate \
        -in /var/lib/openstack/certs/telemetry/default/tls.crt
    ```

    Check that the firewall allows the scrape. The `edpm_telemetry` role opens
    TCP port `9100` in nftables:

    ```bash
    $ sudo nft list ruleset | grep 9100
    ```

5. If the node is not reachable, check it through its out-of-band management
   interface, such as the BMC console, for a hung kernel, kernel panic, boot
   failure, or power failure. For bare-metal nodes provisioned by the data plane
   operator, you can check the power state of the host from the control plane:

    ```bash
    $ oc get baremetalhost -A | grep <short_hostname>
    ```

    This does not apply to virtualized EDPM nodes, which have no `BareMetalHost`.

    After the node is back, check the logs of the previous boot for the cause:

    ```bash
    $ sudo journalctl --list-boots
    $ sudo journalctl -b -1 -p err
    $ sudo last -x | head
    ```

    Previous-boot logs are available only if the journal contains more than one
    boot (check `journalctl --list-boots`). A volatile journal, or a journal that
    contains only the current boot, makes `journalctl -b -1` report
    `No such boot ID in journal`. `last -x` may also be empty; it is best-effort.

## Mitigation

* **The node exporter is stopped or failing:** restart it:

    ```bash
    $ sudo systemctl restart edpm_node_exporter.service
    ```

    If the container keeps failing, or its configuration or certificate is missing,
    run a data plane deployment that includes the `telemetry` service to
    redeploy it:

    ```yaml
    apiVersion: dataplane.openstack.org/v1beta1
    kind: OpenStackDataPlaneDeployment
    metadata:
      name: redeploy-telemetry
      namespace: <namespace>
    spec:
      nodeSets:
        - <nodeset_name>
      servicesOverride:
        - telemetry
    ```

    The deployment must be in the same namespace as the node set.

* **The TLS certificate expired:** certificates on EDPM nodes are not rotated in
  place. In the deployment above, set `servicesOverride` to include both services,
  which installs renewed certificates and restarts the exporter:

    ```yaml
    servicesOverride:
      - install-certs
      - telemetry
    ```

* **The node is down or unreachable:**
  1. Restore the network path or the node, for example by fixing the switch port or
     power-cycling the node through its BMC.
  2. On a Compute node that cannot be recovered quickly, evacuate its
     instances as described in [Compute nodes](common.md#compute-nodes). If
     Instance HA is enabled, check that it evacuated the instances.
  3. On a Networker node, confirm that routers failed over to another gateway
     chassis as described in [Networker nodes](common.md#networker-nodes).

* **The node was removed on purpose:** if the node was removed from service but is
  still in a node set with the `telemetry` service, remove it from the node set, so
  that it is no longer scraped.

To verify recovery, check that the alert has cleared and that the query in step 1
of the diagnosis no longer returns the node. On a Compute node, check that
`nova-compute` is `up` and re-enable it if you disabled it.
