{{- define "tarantool-cluster.clientPasswordSecret" -}}
{{- /* Do not use `default true` on bool — sprig treats false as empty. */ -}}
{{- if .Values.clientPasswordSecret.create }}
{{- if .Values.clientPassword }}
{{- fail "clientPassword in Helm values is forbidden (lands in sh.helm.release Secret). Pre-create a Secret and set clientPasswordSecret.create=false, or leave create=true for lookup/rand generation." -}}
{{- end -}}
{{- $name := include "tarantool-cluster.clientPasswordSecretName" . -}}
{{- $ns := include "tarantool-cluster.namespace" . -}}
{{- $key := .Values.clientPasswordSecret.key | default "password" -}}
{{- $existing := lookup "v1" "Secret" $ns $name -}}
apiVersion: v1
kind: Secret
metadata:
  name: {{ $name | quote }}
  namespace: {{ $ns | quote }}
  labels:
    {{- include "tarantool-cluster.labels" . | nindent 4 }}
  annotations:
    helm.sh/resource-policy: keep
type: Opaque
data:
  {{- if and $existing $existing.data (index $existing.data $key) }}
  {{ $key }}: {{ index $existing.data $key }}
  {{- else }}
  {{ $key }}: {{ randAlphaNum 24 | b64enc }}
  {{- end }}
{{- end }}
{{- end -}}
