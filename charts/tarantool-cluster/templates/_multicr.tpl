{{/*
  Product CR manifests (TarantoolCluster + TarantoolStorage + TarantoolRouters + optional ops CRs).
*/}}
{{- define "tarantool-cluster.multicrObjectMeta" -}}
{{- $name := include "tarantool-cluster.name" . -}}
name: {{ $name | quote }}
namespace: {{ include "tarantool-cluster.namespace" . | quote }}
labels:
  {{- include "tarantool-cluster.labels" . | nindent 2 }}
annotations:
  {{ include "tarantool-cluster.platformJobsServiceAccountAnnKey" . }}: {{ include "tarantool-cluster.jobsServiceAccountName" . | quote }}
  {{- include "tarantool-cluster.platformLifecycleAnnotations" . | nindent 2 }}
  {{- with .Values.annotations }}
  {{- toYaml . | nindent 2 }}
  {{- end }}
{{- end -}}

{{- define "tarantool-cluster.multicrConfigStorage" -}}
{{- $root := . -}}
{{- $cd := $root.Values.configDelivery | default dict -}}
{{- $mode := default "file" $cd.type -}}
{{- if eq $mode "file" -}}
configStorage:
  file: {}
{{- else -}}
{{- fail (printf "configDelivery.type %q unsupported (only file)" $mode) -}}
{{- end -}}
{{- end -}}

{{- define "tarantool-cluster.multicrPersistence" -}}
{{- $v := .v -}}
persistence:
  data:
    size: {{ index $v "dataSize" | quote }}
    storageClassName: {{ required "storage.persistence.storageClassName is required: the operator does not assume a default StorageClass (list the choices with: kubectl get storageclass)" (index $v "storageClassName") | quote }}
  {{- $w := index $v "wal" }}
  {{- if $w.enabled }}
  wal:
    size: {{ default "1Gi" $w.size | quote }}
    {{- if $w.storageClassName }}
    storageClassName: {{ $w.storageClassName | quote }}
    {{- end }}
  {{- end }}
{{- end -}}

{{- define "tarantool-cluster.multicrManifests" -}}
{{- $root := . -}}
{{- $v := dict "root" $root -}}
{{- include "tarantool-cluster.resolveRoles" $v -}}
{{- $name := include "tarantool-cluster.name" $root -}}
{{- $passSecret := include "tarantool-cluster.clientPasswordSecretName" $root -}}
{{- $scaleDown := .Values.scaleDownPolicy | default "Forbid" -}}
apiVersion: tarantool.example.org/v1alpha1
kind: TarantoolCluster
metadata:
  {{- include "tarantool-cluster.multicrObjectMeta" $root | nindent 2 }}
spec:
  image:
    repository: {{ include "tarantool-cluster.imageRepository" $root | quote }}
    tag: {{ $root.Values.image.tag | quote }}
  credentialsSecret: {{ $passSecret | quote }}
  {{- with $root.Values.credentials }}
  credentials:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  {{- include "tarantool-cluster.multicrConfigStorage" $root | nindent 2 }}
  {{- if $root.Values.jobsImage }}
  jobsImage: {{ $root.Values.jobsImage | quote }}
  {{- end }}
  {{- if $root.Values.tls.enabled }}
  tls:
    enabled: true
    {{- if $root.Values.tls.existingSecret }}
    existingSecret: {{ $root.Values.tls.existingSecret | quote }}
    {{- end }}
  {{- end }}
  {{- if eq (include "tarantool-cluster.trustBundleEnabled" $root | toString) "true" }}
  trustBundle:
    name: {{ include "tarantool-cluster.trustBundleSecretName" $root | quote }}
  {{- end }}
  {{- include "tarantool-cluster.configSpec" (dict "config" $root.Values.config "indent" 2) }}
  {{- with $root.Values.spaces }}
  spaces:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  {{- include "tarantool-cluster.multicrBackupSpec" $root }}
---
apiVersion: tarantool.example.org/v1alpha1
kind: TarantoolStorage
metadata:
  name: storages
  namespace: {{ include "tarantool-cluster.namespace" $root | quote }}
  labels:
    {{- include "tarantool-cluster.labels" $root | nindent 4 }}
spec:
  clusterName: {{ $name | quote }}
  replicasets: {{ index $v "shards" | int }}
  replicas: {{ index $v "rf" | int }}
  scaleDownPolicy: {{ $scaleDown | quote }}
  {{- include "tarantool-cluster.multicrPersistence" (dict "v" $v) | nindent 2 }}
  {{- include "tarantool-cluster.rolePodTemplate" (dict "v" $v "role" "storage") | nindent 2 }}
---
apiVersion: tarantool.example.org/v1alpha1
kind: TarantoolRouters
metadata:
  name: routers
  namespace: {{ include "tarantool-cluster.namespace" $root | quote }}
  labels:
    {{- include "tarantool-cluster.labels" $root | nindent 4 }}
spec:
  clusterName: {{ $name | quote }}
  replicas: {{ index $v "routers" | int }}
  {{- with $root.Values.managedServices.router }}
  {{- if .enabled }}
  service:
    enabled: true
    type: {{ .type | default "ClusterIP" | quote }}
    {{- with .annotations }}
    annotations:
      {{- toYaml . | nindent 6 }}
    {{- end }}
  {{- end }}
  {{- end }}
  {{- include "tarantool-cluster.rolePodTemplate" (dict "v" $v "role" "router") | nindent 2 }}
{{- include "tarantool-cluster.multicrOpsManifests" (dict "root" $root "name" $name "apiGroup" "tarantool.example.org/v1alpha1" "restoreKind" "TarantoolRestore") }}
{{- end -}}
