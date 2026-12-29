{{/*
  Scheduled full backup block for product cluster CR spec.
  Params: root
*/}}
{{- define "tarantool-cluster.multicrBackupSpec" -}}
{{- $root := . -}}
{{- if and $root.Values.backup.boxBackup $root.Values.backup.boxBackup.enabled }}
{{- if not $root.Values.backup.destination }}
{{- fail "backup.destination is required when backup.boxBackup.enabled" }}
{{- end }}
  backup:
    enabled: true
    destination: {{ $root.Values.backup.destination | quote }}
    s3SecretRef: {{ $root.Values.backup.s3SecretName | quote }}
    schedule: {{ $root.Values.backup.boxBackup.schedule | default "0 22 * * *" | quote }}
    {{- if $root.Values.backup.boxBackup.retentionCount }}
    retention: {{ $root.Values.backup.boxBackup.retentionCount }}
    {{- end }}
{{- end }}
{{- end -}}
{{/*
  Optional restore ops CR manifest.
  Params: root, name, apiGroup, restoreKind
*/}}
{{- define "tarantool-cluster.multicrOpsManifests" -}}
{{- $root := .root -}}
{{- $name := .name -}}
{{- $apiGroup := .apiGroup -}}
{{- $restoreKind := .restoreKind -}}
{{- if $root.Values.restore.enabled }}
---
apiVersion: {{ $apiGroup }}
kind: {{ $restoreKind }}
metadata:
  name: {{ printf "%s-restore" $name | quote }}
  namespace: {{ include "tarantool-cluster.namespace" $root | quote }}
  labels:
    {{- include "tarantool-cluster.labels" $root | nindent 4 }}
spec:
  clusterName: {{ $name | quote }}
  destination: {{ $root.Values.restore.destination | default $root.Values.backup.destination | quote }}
  s3SecretRef: {{ $root.Values.restore.s3SecretName | default $root.Values.backup.s3SecretName | quote }}
  {{- if $root.Values.restore.archive }}
  archive: {{ $root.Values.restore.archive | quote }}
  {{- end }}
  kind: {{ $root.Values.restore.kind | default "auto" | quote }}
  {{- if hasKey $root.Values.restore "includeWal" }}
  includeWal: {{ $root.Values.restore.includeWal }}
  {{- end }}
{{- end }}
{{- end -}}
