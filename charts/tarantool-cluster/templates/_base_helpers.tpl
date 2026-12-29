{{- define "tarantool-cluster.name" -}}
{{- .Values.name | default .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "tarantool-cluster.chartName" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "tarantool-cluster.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- include "tarantool-cluster.chartName" . -}}
{{- end -}}
{{- end -}}

{{/* Target namespace: values.namespace, else helm --namespace / Release.Namespace. */}}
{{- define "tarantool-cluster.namespace" -}}
{{- default .Release.Namespace .Values.namespace | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "tarantool-cluster.labels" -}}
app.kubernetes.io/name: {{ .Values.app.name | default (include "tarantool-cluster.chartName" .) }}
app.kubernetes.io/instance: {{ include "tarantool-cluster.name" . }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ .Chart.Name }}-{{ .Chart.Version }}
{{- with .Values.labels }}
{{ toYaml . }}
{{- end }}
{{- end -}}

{{- define "tarantool-cluster.resourcePrefix" -}}
{{- if .Values.app.resourcePrefix -}}
{{- .Values.app.resourcePrefix -}}
{{- else if .Values.app.useFullnamePrefix -}}
{{- include "tarantool-cluster.fullname" . -}}
{{- else -}}
{{- include "tarantool-cluster.name" . -}}
{{- end -}}
{{- end -}}

{{/* Ops Jobs SA: explicit name, else {prefix}-jobs (never the operator SA). */}}
{{- define "tarantool-cluster.jobsServiceAccountName" -}}
{{- if .Values.jobsServiceAccount.name -}}
{{- .Values.jobsServiceAccount.name -}}
{{- else -}}
{{- printf "%s-jobs" (include "tarantool-cluster.resourcePrefix" .) -}}
{{- end -}}
{{- end -}}

{{/* Platform operator metadata domain (labels/annotations on Pods, Jobs, CR). */}}
{{- define "tarantool-cluster.platformDomain" -}}
tarantool.example.org
{{- end -}}

{{- define "tarantool-cluster.platformJobsServiceAccountAnnKey" -}}
{{- printf "%s/jobs-serviceaccount" (include "tarantool-cluster.platformDomain" .) -}}
{{- end -}}

{{/* Operator lifecycle + observability annotations on product cluster CRs. */}}
{{- define "tarantool-cluster.observabilityMetricsEnabled" -}}
{{- $obs := .Values.observability | default dict -}}
{{- $ms := .Values.managedServices | default dict -}}
{{- if or $obs.enabled (dig "metrics" "enabled" false $ms) -}}true{{- end -}}
{{- end -}}

{{- define "tarantool-cluster.observabilityServiceMonitorEnabled" -}}
{{- $obs := .Values.observability | default dict -}}
{{- $ms := .Values.managedServices | default dict -}}
{{- if dig "serviceMonitor" "enabled" false $ms -}}true
{{- else if $obs.enabled -}}
{{- if hasKey $obs "serviceMonitor" -}}
{{- if $obs.serviceMonitor -}}true{{- end -}}
{{- else -}}true{{- end -}}
{{- end -}}
{{- end -}}

{{- define "tarantool-cluster.observabilityPrometheusRuleEnabled" -}}
{{- $obs := .Values.observability | default dict -}}
{{- $ms := .Values.managedServices | default dict -}}
{{- if dig "prometheusRule" "enabled" false $ms -}}true
{{- else if $obs.enabled -}}
{{- if hasKey $obs "prometheusRule" -}}
{{- if $obs.prometheusRule -}}true{{- end -}}
{{- else -}}true{{- end -}}
{{- end -}}
{{- end -}}

{{- define "tarantool-cluster.platformLifecycleAnnotations" -}}
{{- $dom := include "tarantool-cluster.platformDomain" . -}}
{{- $obs := .Values.observability | default dict -}}
{{- $ms := .Values.managedServices | default dict -}}
{{- $legacySM := dig "serviceMonitor" dict $ms -}}
{{- if eq (include "tarantool-cluster.observabilityMetricsEnabled" .) "true" }}
{{ printf "%s/metrics-service" $dom }}: "true"
{{- end }}
{{- if and (eq (include "tarantool-cluster.observabilityMetricsEnabled" .) "true") (eq (include "tarantool-cluster.observabilityServiceMonitorEnabled" .) "true") }}
{{ printf "%s/service-monitor" $dom }}: "true"
{{- with coalesce $obs.interval $legacySM.interval }}
{{ printf "%s/service-monitor/interval" $dom }}: {{ . | quote }}
{{- end }}
{{- with coalesce $obs.scrapePath $legacySM.scrapePath }}
{{ printf "%s/service-monitor/path" $dom }}: {{ . | quote }}
{{- end }}
{{- end }}
{{- if and (eq (include "tarantool-cluster.observabilityMetricsEnabled" .) "true") (eq (include "tarantool-cluster.observabilityPrometheusRuleEnabled" .) "true") }}
{{ printf "%s/prometheus-rule" $dom }}: "true"
{{- end }}
{{- with .Values.primaryUpdateMethod }}
{{ printf "%s/primary-update-method" $dom }}: {{ . | quote }}
{{- end }}
{{- with .Values.pvcRetention }}
{{ printf "%s/pvc-retention" $dom }}: {{ . | quote }}
{{- end }}
{{- with .Values.scaleDownPolicy }}
{{ printf "%s/scale-down-policy" $dom }}: {{ . | quote }}
{{- end }}
{{- $podRecovery := .Values.podRecovery | default dict -}}
{{- if $podRecovery.enabled }}
{{ printf "%s/pod-recovery" $dom }}: "true"
{{- end }}
{{- end -}}

{{- define "tarantool-cluster.clientPasswordSecretName" -}}
{{- .Values.clientPasswordSecret.name | default (printf "%s-client-password" (include "tarantool-cluster.resourcePrefix" .)) -}}
{{- end -}}

{{/* App image repository with optional global.imageRegistry prefix. */}}
{{- define "tarantool-cluster.imageRepository" -}}
{{- $global := .Values.global | default dict -}}
{{- $reg := $global.imageRegistry | default "" -}}
{{- $repo := .Values.image.repository -}}
{{- if $reg -}}
{{- printf "%s/%s" $reg $repo -}}
{{- else -}}
{{- $repo -}}
{{- end -}}
{{- end -}}

