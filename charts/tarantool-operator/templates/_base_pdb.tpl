{{- define "tarantool-operator.base.pdb" -}}
{{- if .Values.podDisruptionBudget.enabled }}
apiVersion: policy/v1
kind: PodDisruptionBudget
metadata:
  name: {{ include "tarantool-operator.base.fullname" . }}-lifecycle
  namespace: {{ include "tarantool-operator.base.namespace" . | quote }}
  labels:
    {{- include "tarantool-operator.base.labels" . | nindent 4 }}
    app.kubernetes.io/component: lifecycle-manager
spec:
  selector:
    matchLabels:
      {{- include "tarantool-operator.base.selectorLabels" . | nindent 6 }}
  {{- with .Values.podDisruptionBudget.minAvailable }}
  minAvailable: {{ . }}
  {{- else }}
  maxUnavailable: {{ .Values.podDisruptionBudget.maxUnavailable | default 1 }}
  {{- end }}
{{- end }}
{{- end -}}
