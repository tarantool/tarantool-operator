{{- define "tarantool-cluster.jobsRBAC" -}}
{{- if .Values.jobsServiceAccount.create }}
{{- $jobsSA := include "tarantool-cluster.jobsServiceAccountName" . -}}
{{- $prefix := include "tarantool-cluster.resourcePrefix" . -}}
apiVersion: v1
kind: ServiceAccount
metadata:
  name: {{ $jobsSA | quote }}
  namespace: {{ include "tarantool-cluster.namespace" . | quote }}
  labels:
    {{- include "tarantool-cluster.labels" . | nindent 4 }}
    app.kubernetes.io/component: jobs
---
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: {{ $prefix }}-jobs
  namespace: {{ include "tarantool-cluster.namespace" . | quote }}
  labels:
    {{- include "tarantool-cluster.labels" . | nindent 4 }}
rules:
  - apiGroups: [""]
    resources: [pods]
    verbs: [get, list, watch, delete]
  # The backup member Jobs copy the files of a running storage pod with
  # kubectl exec, so they do not mount its volume.
  - apiGroups: [""]
    resources: [pods/exec]
    verbs: [create]
  - apiGroups: [batch]
    resources: [jobs]
    verbs: [get, list, watch, create, update, patch, delete]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: {{ $prefix }}-jobs
  namespace: {{ include "tarantool-cluster.namespace" . | quote }}
  labels:
    {{- include "tarantool-cluster.labels" . | nindent 4 }}
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: {{ $prefix }}-jobs
subjects:
  - kind: ServiceAccount
    name: {{ $jobsSA | quote }}
    namespace: {{ include "tarantool-cluster.namespace" . | quote }}
{{- end }}
{{- end -}}
