# InstanceCrashed

# IMPORTANT - This alert is unlikely to fire in an unmodified RHOSO environment.

## In order to detect guest kernel panics the following things are required:

* A panic or watchdog device added to the VM config
* The `pvpanic` or `i6300esb` kernel driver inside the VM
  * If using watchdog + i6300esb, a userspace daemon must also feed /dev/watchdog
  * Without the pvpanic or watchdog machinery, libvirt will never see the guest crash.
* `<on_crash>preserve</on_crash>` in the VM config
  * Without "preserve", it's impossible to investigate the crash as described below.
* Even with all this in place, Nova will auto-clear the alarm
  * It finds the state mismatched and shuts off the VM

# ^^^^^ IMPORTANT ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

## Meaning

This alert fires when an OpenStack instance is in the libvirt `crashed` domain state.

The guest VM has crashed, for example because the guest operating system panicked or the guest process terminated abnormally. This alert does not catch every guest failure, for example a hung or unresponsive guest does not produce a crashed power state. 

## Impact

The affected instance is down: its workloads are unavailable and unsaved in-memory state is lost. The failure is scoped to a single instance; the control plane and other instances are not directly affected.

If several instances on the same Compute node (`fqdn` label) crash at the same time, suspect a host-level problem, such as failing hardware, storage connectivity, a host kernel fault, or hypervisor OOM.

## Diagnosis

1. Inspect the instance with the OpenStack CLI. Access the OpenStackClient pod as described in [Access the cloud](https://docs.redhat.com/en/documentation/red_hat_openstack_services_on_openshift/18.0/install-assembly_accessing_the_rhoso_cloud):

    ```bash
    $ oc rsh -n openstack openstackclient
    ```

   Then run the following commands with the UUID from the `resource` label:

    ```bash
    $ openstack server show <instance_uuid>
    $ openstack console log show --lines 200 <instance_uuid>
    ```

   Check the `status`, `OS-EXT-STS:power_state`, `OS-EXT-STS:vm_state`, `OS-EXT-SRV-ATTR:hypervisor_hostname`, and `OS-EXT-SRV-ATTR:instance_name` fields. Telemetry and nova can lag behind each other: an instance that nova has already reconciled typically shows `SHUTOFF`, while an `ACTIVE` status alone does not prove that the guest is healthy. Look for kernel panic or fatal error messages in the console log. An empty console log does not rule out a crash.

3. Log in to the Compute node reported by the `fqdn` label and confirm the domain state, using the `OS-EXT-SRV-ATTR:instance_name` value from the previous step:

    ```bash
    $ virsh domstate <instance_name> --reason
    crashed (panicked)
    ```

   Inspect the host around the time of the alert, correlating entries with the instance: guest panic or QEMU errors in `/var/log/libvirt/qemu/<instance_name>.log`, and host events such as OOM kills, storage I/O errors, or hardware errors in `journalctl`. For detailed procedures, see [Diagnosing virtual machine problems](https://docs.redhat.com/en/documentation/red_hat_enterprise_linux/9/html/configuring_and_managing_virtualization/diagnosing-virtual-machine-problems_configuring-and-managing-virtualization) (RHEL 9) or [Diagnose virtual machine problems](https://docs.redhat.com/en/documentation/red_hat_enterprise_linux/10/deploy-diagnosing_virtual_machine_problems) (RHEL 10).

   Preserve the console log output and the relevant host logs before restarting the instance. If analysis of the guest memory is needed, dump the guest core before restarting, because restarting discards the guest memory. See *Dumping a virtual machine core* in the RHEL virtualization documentation linked above.

## Mitigation

1. If multiple instances crashed on the same Compute node, address the host problem first. If necessary, move the remaining instances to other Compute nodes as described in [Migrate instances between Compute nodes](https://docs.redhat.com/en/documentation/red_hat_openstack_services_on_openshift/18.0/configure-assembly_migrating_virtual_machine_instances_between_compute_nodes).

2. Coordinate with the instance owner and finish evidence collection, then restart the instance through nova. If nova already marked the instance `SHUTOFF`, start it; otherwise perform a hard reboot, which power-cycles the instance and discards its in-memory state:

    ```bash
    $ openstack server start <instance_uuid>
    $ openstack server reboot --hard <instance_uuid>
    ```

   For other instance lifecycle operations, such as rescue or rebuild, see [Manage an instance](https://docs.redhat.com/en/documentation/red_hat_openstack_services_on_openshift/18.0/administer-assembly_managing_an_instance).

3. Verify the recovery:

    ```bash
    $ openstack server show <instance_uuid>
    ```

   Confirm that the instance reaches `ACTIVE` with a running power state and that the guest boots correctly. After the next Ceilometer polling cycle, `ceilometer_power_state` for the instance returns to `1` (`VIR_DOMAIN_RUNNING`) and the alert clears. A series that disappears is not confirmation of recovery; verify the instance through nova.

4. If the instance crashes repeatedly, compare the console logs of each occurrence. Repeated identical panics point to a guest-side fault, such as a corrupted image or faulty driver, and the instance may need to be rescued or rebuilt from an image or snapshot. Crashes of different instances on the same host point to a host-side fault.

If you cannot resolve the issue, gather diagnostics with the [Gather control plane and data plane diagnostics](https://docs.redhat.com/en/documentation/red_hat_openstack_services_on_openshift/18.0/troubleshoot-proc_collecting_data_on_the_rhoso_control_plane) must-gather tool and open a support case on the [Red Hat Customer Portal](https://access.redhat.com/support/cases/), attaching the instance UUID, project, Compute node, alert timestamps, and the artifacts gathered during diagnosis.
