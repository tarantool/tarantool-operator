{{- define "tarantool-operator.base.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "tarantool-operator.base.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- include "tarantool-operator.base.name" . -}}
{{- end -}}
{{- end -}}

{{- define "tarantool-operator.base.namespace" -}}
{{- default .Release.Namespace .Values.namespace -}}
{{- end -}}

{{- define "tarantool-operator.base.labels" -}}
app.kubernetes.io/name: {{ include "tarantool-operator.base.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ .Chart.Name }}-{{ .Chart.Version }}
{{- with .Values.commonLabels }}
{{ toYaml . }}
{{- end }}
{{- end -}}

{{- define "tarantool-operator.base.selectorLabels" -}}
app.kubernetes.io/name: {{ include "tarantool-operator.base.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- with .Values.operator.extraSelectorLabels }}
{{ toYaml . }}
{{- end }}
{{- end -}}

{{- define "tarantool-operator.base.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default (include "tarantool-operator.base.fullname" .) .Values.serviceAccount.name -}}
{{- else -}}
{{- default "default" .Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}

{{- define "tarantool-operator.base.image" -}}
{{- if .Values.image.full -}}
{{- .Values.image.full -}}
{{- else if .Values.imageRegistry -}}
{{- printf "%s/%s:%s" .Values.imageRegistry .Values.image.repository .Values.image.tag -}}
{{- else -}}
{{- printf "%s:%s" .Values.image.repository .Values.image.tag -}}
{{- end -}}
{{- end -}}

{{- define "tarantool-operator.base.jobsImage" -}}
{{- if .Values.jobsImage.full -}}
{{- .Values.jobsImage.full -}}
{{- else if .Values.imageRegistry -}}
{{- printf "%s/%s:%s" .Values.imageRegistry .Values.jobsImage.repository .Values.jobsImage.tag -}}
{{- else -}}
{{- printf "%s:%s" .Values.jobsImage.repository .Values.jobsImage.tag -}}
{{- end -}}
{{- end -}}

{{- define "tarantool-operator.base.instanceManagerImage" -}}
{{- if and .Values.instanceManager .Values.instanceManager.image .Values.instanceManager.image.full -}}
{{- .Values.instanceManager.image.full -}}
{{- else if and .Values.instanceManager .Values.instanceManager.image .Values.instanceManager.image.repository -}}
{{- if .Values.imageRegistry -}}
{{- printf "%s/%s:%s" .Values.imageRegistry .Values.instanceManager.image.repository .Values.instanceManager.image.tag -}}
{{- else -}}
{{- printf "%s:%s" .Values.instanceManager.image.repository .Values.instanceManager.image.tag -}}
{{- end -}}
{{- else -}}
{{- include "tarantool-operator.base.image" . -}}
{{- end -}}
{{- end -}}

{{- define "tarantool-operator.base.webhookServiceName" -}}
{{- printf "%s-webhook" (include "tarantool-operator.base.fullname" .) -}}
{{- end -}}

{{- define "tarantool-operator.base.webhookSecretName" -}}
{{- default (printf "%s-webhook-certs" (include "tarantool-operator.base.fullname" .)) .Values.webhook.secretName -}}
{{- end -}}

{{- define "tarantool-operator.base.webhookCerts" -}}
{{- $ns := include "tarantool-operator.base.namespace" . -}}
{{- $secretName := include "tarantool-operator.base.webhookSecretName" . -}}
{{- $svc := include "tarantool-operator.base.webhookServiceName" . -}}
{{- $existing := lookup "v1" "Secret" $ns $secretName -}}
{{- if and $existing $existing.data (index $existing.data "tls.crt") (index $existing.data "tls.key") -}}
caCert: {{ index $existing.data "ca.crt" | default (index $existing.data "tls.crt") }}
tlsCert: {{ index $existing.data "tls.crt" }}
tlsKey: {{ index $existing.data "tls.key" }}
{{- else -}}
{{- $cn := printf "%s.%s.svc" $svc $ns -}}
{{- $dns := concat (list $cn (printf "%s.%s.svc.cluster.local" $svc $ns)) (.Values.webhook.extraDNSNames | default list) -}}
{{- $ips := .Values.webhook.extraIPs | default list -}}
{{- $ca := genCA (printf "%s-webhook-ca" (include "tarantool-operator.base.fullname" .)) 3650 -}}
{{- $cert := genSignedCert $cn $ips $dns 365 $ca -}}
caCert: {{ $ca.Cert | b64enc }}
tlsCert: {{ $cert.Cert | b64enc }}
tlsKey: {{ $cert.Key | b64enc }}
{{- end -}}
{{- end -}}

{{- define "tarantool-operator.base.metricsPort" -}}
{{- $addr := .Values.metrics.bindAddress | default ":8080" | toString -}}
{{- if contains ":" $addr -}}
{{- $addr | splitList ":" | last -}}
{{- else -}}
{{- $addr -}}
{{- end -}}
{{- end -}}
