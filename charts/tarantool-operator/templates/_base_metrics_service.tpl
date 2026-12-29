{{- define "tarantool-operator.base.metricsService" -}}
{{- if and .Values.metrics.service .Values.metrics.service.enabled }}
apiVersion: v1
kind: Service
metadata:
  name: {{ include "tarantool-operator.base.fullname" . }}-metrics
  namespace: {{ include "tarantool-operator.base.namespace" . | quote }}
  labels:
    {{- include "tarantool-operator.base.labels" . | nindent 4 }}
  {{- with .Values.metrics.service.annotations }}
  annotations:
    {{- toYaml . | nindent 4 }}
  {{- end }}
spec:
  type: {{ .Values.metrics.service.type | default "ClusterIP" | quote }}
  ports:
    - name: metrics
      port: {{ .Values.metrics.service.port | default (include "tarantool-operator.base.metricsPort" .) }}
      targetPort: metrics
      protocol: TCP
      {{- if .Values.metrics.secure }}
      appProtocol: https
      {{- end }}
  selector:
    {{- include "tarantool-operator.base.selectorLabels" . | nindent 4 }}
{{- end }}
{{- end -}}
