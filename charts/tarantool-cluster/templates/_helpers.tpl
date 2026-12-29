{{- define "tarantool-cluster.anyBackup" -}}
{{- $b := .Values.backup -}}
{{- $b.boxBackup.enabled -}}
{{- end -}}

{{- define "tarantool-cluster.trustBundleSecretName" -}}
{{- if .Values.trustBundle.existingSecret -}}
{{- .Values.trustBundle.existingSecret -}}
{{- else -}}
{{- printf "%s-ca-certificate-bundle" (include "tarantool-cluster.name" .) -}}
{{- end -}}
{{- end -}}

{{- define "tarantool-cluster.trustBundleEnabled" -}}
{{- if or .Values.trustBundle.enabled .Values.trustBundle.existingSecret -}}true{{- end -}}
{{- end -}}
