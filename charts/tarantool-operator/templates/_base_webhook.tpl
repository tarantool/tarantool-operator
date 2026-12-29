{{- define "tarantool-operator.base.webhook" -}}
{{- if .Values.webhook.enabled }}
{{- $wh := required "operator.webhook is required when webhook.enabled" .Values.operator.webhook -}}
{{- $apiGroup := required "operator.apiGroup is required" .Values.operator.apiGroup -}}
{{- $ns := include "tarantool-operator.base.namespace" . -}}
{{- $svc := include "tarantool-operator.base.webhookServiceName" . -}}
{{- $secretName := include "tarantool-operator.base.webhookSecretName" . -}}
{{- $certManager := .Values.webhook.certManager | default false -}}
{{- $certs := dict -}}
{{- if not $certManager -}}
{{- $certs = include "tarantool-operator.base.webhookCerts" . | fromYaml -}}
{{- end -}}
{{- $ca := .Values.webhook.caBundle | default "" -}}
{{- if and (not $certManager) (not $ca) -}}
{{- $ca = index $certs "caCert" | default "" -}}
{{- end -}}
{{- if and (not $certManager) (not $ca) -}}
{{- fail "webhook.enabled=true without certManager requires generated certs or webhook.caBundle" -}}
{{- end }}
{{- if $certManager }}
apiVersion: cert-manager.io/v1
kind: Issuer
metadata:
  name: {{ include "tarantool-operator.base.fullname" . }}-webhook-selfsigned
  namespace: {{ $ns | quote }}
  labels:
    {{- include "tarantool-operator.base.labels" . | nindent 4 }}
spec:
  selfSigned: {}
---
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: {{ $secretName | quote }}
  namespace: {{ $ns | quote }}
  labels:
    {{- include "tarantool-operator.base.labels" . | nindent 4 }}
spec:
  secretName: {{ $secretName | quote }}
  dnsNames:
    - {{ printf "%s.%s.svc" $svc $ns | quote }}
    - {{ printf "%s.%s.svc.cluster.local" $svc $ns | quote }}
    {{- range (.Values.webhook.extraDNSNames | default list) }}
    - {{ . | quote }}
    {{- end }}
  {{- with .Values.webhook.extraIPs }}
  ipAddresses:
    {{- range . }}
    - {{ . | quote }}
    {{- end }}
  {{- end }}
  issuerRef:
    name: {{ include "tarantool-operator.base.fullname" . }}-webhook-selfsigned
    kind: Issuer
{{- else }}
apiVersion: v1
kind: Secret
metadata:
  name: {{ $secretName | quote }}
  namespace: {{ $ns | quote }}
  labels:
    {{- include "tarantool-operator.base.labels" . | nindent 4 }}
    app.kubernetes.io/component: webhook
type: kubernetes.io/tls
data:
  ca.crt: {{ index $certs "caCert" | quote }}
  tls.crt: {{ index $certs "tlsCert" | quote }}
  tls.key: {{ index $certs "tlsKey" | quote }}
{{- end }}
---
apiVersion: v1
kind: Service
metadata:
  name: {{ $svc | quote }}
  namespace: {{ $ns | quote }}
  labels:
    {{- include "tarantool-operator.base.labels" . | nindent 4 }}
    app.kubernetes.io/component: webhook
spec:
  ports:
    - name: https
      port: 443
      protocol: TCP
      targetPort: webhook
  selector:
    {{- include "tarantool-operator.base.selectorLabels" . | nindent 4 }}
---
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingWebhookConfiguration
metadata:
  name: {{ include "tarantool-operator.base.fullname" . }}-validate
  labels:
    {{- include "tarantool-operator.base.labels" . | nindent 4 }}
  {{- if $certManager }}
  annotations:
    cert-manager.io/inject-ca-from: {{ printf "%s/%s" $ns $secretName | quote }}
  {{- end }}
webhooks:
  - name: {{ required "operator.webhook.validateName" $wh.validateName | quote }}
    admissionReviewVersions: ["v1"]
    clientConfig:
      {{- if .Values.webhook.url }}
      url: {{ printf "%s%s" (trimSuffix "/" .Values.webhook.url) $wh.validatePath | quote }}
      {{- else }}
      service:
        name: {{ $svc }}
        namespace: {{ $ns }}
        path: {{ $wh.validatePath | quote }}
        port: 443
      {{- end }}
      {{- if not $certManager }}
      caBundle: {{ $ca | quote }}
      {{- end }}
    failurePolicy: {{ .Values.webhook.failurePolicy | default "Fail" }}
    sideEffects: None
    timeoutSeconds: {{ .Values.webhook.timeoutSeconds | default 10 }}
    rules:
      - apiGroups: [{{ $apiGroup | quote }}]
        apiVersions: ["v1alpha1"]
        operations: ["CREATE", "UPDATE"]
        resources: [{{ $wh.resource | quote }}]
        scope: Namespaced
---
apiVersion: admissionregistration.k8s.io/v1
kind: MutatingWebhookConfiguration
metadata:
  name: {{ include "tarantool-operator.base.fullname" . }}-mutate
  labels:
    {{- include "tarantool-operator.base.labels" . | nindent 4 }}
  {{- if $certManager }}
  annotations:
    cert-manager.io/inject-ca-from: {{ printf "%s/%s" $ns $secretName | quote }}
  {{- end }}
webhooks:
  - name: {{ required "operator.webhook.mutateName" $wh.mutateName | quote }}
    admissionReviewVersions: ["v1"]
    clientConfig:
      {{- if .Values.webhook.url }}
      url: {{ printf "%s%s" (trimSuffix "/" .Values.webhook.url) $wh.mutatePath | quote }}
      {{- else }}
      service:
        name: {{ $svc }}
        namespace: {{ $ns }}
        path: {{ $wh.mutatePath | quote }}
        port: 443
      {{- end }}
      {{- if not $certManager }}
      caBundle: {{ $ca | quote }}
      {{- end }}
    failurePolicy: {{ .Values.webhook.failurePolicy | default "Fail" }}
    sideEffects: None
    timeoutSeconds: {{ .Values.webhook.timeoutSeconds | default 10 }}
    rules:
      - apiGroups: [{{ $apiGroup | quote }}]
        apiVersions: ["v1alpha1"]
        operations: ["CREATE", "UPDATE"]
        resources: [{{ $wh.resource | quote }}]
        scope: Namespaced
{{- end }}
{{- end -}}
