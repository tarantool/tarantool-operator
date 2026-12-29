{{- define "tarantool-operator.name" -}}
{{- include "tarantool-operator.base.name" . -}}
{{- end -}}

{{- define "tarantool-operator.fullname" -}}
{{- default .Chart.Name .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/* Target namespace: values.namespace, else helm --namespace / Release.Namespace. */}}
{{- define "tarantool-operator.namespace" -}}
{{- default .Release.Namespace .Values.namespace | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "tarantool-operator.labels" -}}
{{- include "tarantool-operator.base.labels" . -}}
{{- end -}}

{{- define "tarantool-operator.selectorLabels" -}}
app.kubernetes.io/name: {{ include "tarantool-operator.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
control-plane: lifecycle-manager
{{- end -}}

{{- define "tarantool-operator.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default "tarantool-operator-controller-manager" .Values.serviceAccount.name -}}
{{- else -}}
{{- required "serviceAccount.name required when create=false" .Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}

{{/*
Resolve image ref: prefer .full, else optional imageRegistry + repository:tag.
If repository already looks like host/path (contains '.' or ':' before first '/'), skip prefix.
*/}}
{{- define "tarantool-operator.resolveImage" -}}
{{- $full := index . "full" -}}
{{- $repo := index . "repository" -}}
{{- $tag := index . "tag" -}}
{{- $reg := index . "registry" -}}
{{- if $full -}}
{{- $full -}}
{{- else if and $reg $repo -}}
{{- $head := regexFind "^[^/]+" $repo -}}
{{- if or (contains "." $head) (contains ":" $head) (eq $head "localhost") -}}
{{- printf "%s:%s" $repo $tag -}}
{{- else -}}
{{- printf "%s/%s:%s" $reg $repo $tag -}}
{{- end -}}
{{- else -}}
{{- printf "%s:%s" $repo $tag -}}
{{- end -}}
{{- end -}}

{{- define "tarantool-operator.image" -}}
{{- include "tarantool-operator.resolveImage" (dict
  "full" .Values.image.full
  "repository" .Values.image.repository
  "tag" .Values.image.tag
  "registry" .Values.imageRegistry
) -}}
{{- end -}}

{{- define "tarantool-operator.jobsImage" -}}
{{- include "tarantool-operator.resolveImage" (dict
  "full" .Values.jobsImage.full
  "repository" .Values.jobsImage.repository
  "tag" .Values.jobsImage.tag
  "registry" .Values.imageRegistry
) -}}
{{- end -}}

{{/* Image with /tarantool-im; empty Values → same as operator image (default-on IM). */}}
{{- define "tarantool-operator.instanceManagerImage" -}}
{{- if and .Values.instanceManager .Values.instanceManager.image .Values.instanceManager.image.full -}}
{{- .Values.instanceManager.image.full -}}
{{- else if and .Values.instanceManager .Values.instanceManager.image .Values.instanceManager.image.repository -}}
{{- include "tarantool-operator.resolveImage" (dict
  "full" ""
  "repository" .Values.instanceManager.image.repository
  "tag" .Values.instanceManager.image.tag
  "registry" .Values.imageRegistry
) -}}
{{- else -}}
{{- include "tarantool-operator.image" . -}}
{{- end -}}
{{- end -}}

{{/* Trust bundle Secret in the operator namespace (manager outbound TLS). */}}
{{- define "tarantool-operator.trustBundleSecretName" -}}
{{- if .Values.trustBundle.existingSecret -}}
{{- .Values.trustBundle.existingSecret -}}
{{- else -}}
{{- printf "%s-ca-certificate-bundle" (include "tarantool-operator.fullname" .) -}}
{{- end -}}
{{- end -}}

{{- define "tarantool-operator.trustBundleEnabled" -}}
{{- if or .Values.trustBundle.enabled .Values.trustBundle.existingSecret -}}true{{- end -}}
{{- end -}}

{{/* Last host:port component → containerPort (supports :8443 and 127.0.0.1:8080). */}}
{{- define "tarantool-operator.metricsPort" -}}
{{- $addr := .Values.metrics.bindAddress | default ":8443" | toString -}}
{{- if contains ":" $addr -}}
{{- $addr | splitList ":" | last -}}
{{- else -}}
{{- $addr -}}
{{- end -}}
{{- end -}}

{{- define "tarantool-operator.healthPort" -}}
{{- $addr := .Values.health.bindAddress | default ":8081" | toString -}}
{{- if contains ":" $addr -}}
{{- $addr | splitList ":" | last -}}
{{- else -}}
{{- $addr -}}
{{- end -}}
{{- end -}}

{{- define "tarantool-operator.webhookServiceName" -}}
{{- include "tarantool-operator.base.webhookServiceName" . -}}
{{- end -}}

{{- define "tarantool-operator.webhookSecretName" -}}
{{- include "tarantool-operator.base.webhookSecretName" . -}}
{{- end -}}

{{- define "tarantool-operator.webhookCerts" -}}
{{- include "tarantool-operator.base.webhookCerts" . -}}
{{- end -}}

{{/* Namespaces for Secrets Role + --secret-namespaces. */}}
{{- define "tarantool-operator.secretNamespaces" -}}
{{- $namespaces := .Values.rbac.secretNamespaces | default list -}}
{{- if eq (len $namespaces) 0 -}}
{{- $namespaces = list (include "tarantool-operator.namespace" .) -}}
{{- end -}}
{{- join "," $namespaces -}}
{{- end -}}
