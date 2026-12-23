# Alertmanager sample rules

This document outlines the custom Alertmanager alerting rules for monitoring an OpenStack deployment running on top of an OpenShift cluster. The sample alerts are divided into three main groups: services status alerts, nodes status alerts, and instances status alerts.

> **NOTE:** The samples provided in this document are intended as examples for guidance only. You should review and adapt them to fit the specific metrics, labels, and operational context of your environment. Thresholds for resource utilization, in particular, may need significant tuning based on your workload patterns and capacity planning.

## OpenStack Observability Services Status Alerts

This group of alerts monitors the availability of core OpenStack services. These alerts are critical as they indicate a direct impact on the functionality of OpenStack APIs.

## OpenStack Observability Nodes Status Alerts

This group of alerts monitors the fundamental compute and resources managed by the OpenStack deployment. These alerts help prevent service degradation by providing early warnings about resource exhaustion.

## OpenStack Observability Instances Status Alerts

This group of alerts monitors the virtual machine instances deployed by OpenStack. These alerts are for monitoring the health of the workload itself.

## Other AlertmanagerConfig Resources

### Email Notifications (`alertmanager-config-email.yaml`)

Routes alerts to email receivers based on severity with distinct templates:
- **CRITICAL** alerts → `email-critical` receiver, red theme
- **WARNING** alerts → `email-warning` receiver, orange theme
- **Misconfigured** alerts (missing or invalid severity) → `email-default` receiver (amber theme with fix instructions)

All receivers send one notification per alert instance, grouped by alertname and identifying labels to avoid merging alerts from different hosts or resources.

To use SMTP password auth, create a secret like this in the same namespace as the AlertmanagerConfig:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: alertmanager-smtp-secret
stringData:
  password: "your_password"
```
