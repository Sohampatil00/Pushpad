# Kubernetes Runtime Adapter

Pushpad now includes a manifest generator under `internal/kubernetes`. It produces a Deployment and Service for a promoted application with:

- project and deployment ownership labels;
- non-root execution;
- RuntimeDefault seccomp profile;
- dropped Linux capabilities;
- CPU and memory requests/limits;
- HTTP readiness probes;
- a stable Service target for future Ingress routing.

The Docker runtime remains the default. Kubernetes build execution still requires a cluster image-builder strategy such as Kaniko or BuildKit and is intentionally not enabled by the worker yet.

Before enabling this adapter for public workloads, add namespaces, service accounts, ResourceQuota, LimitRange, NetworkPolicy, Pod Security Admission, image policies, and a dedicated build sandbox.
