{{- define "tarantool-operator.base.serviceAccount" -}}
{{- if .Values.serviceAccount.create }}
apiVersion: v1
kind: ServiceAccount
metadata:
  name: {{ include "tarantool-operator.base.serviceAccountName" . }}
  namespace: {{ include "tarantool-operator.base.namespace" . | quote }}
  labels:
    {{- include "tarantool-operator.base.labels" . | nindent 4 }}
{{- end }}
{{- end -}}
