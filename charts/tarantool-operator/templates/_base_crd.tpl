{{- define "tarantool-operator.base.crd" -}}
{{- /*
  CRD via templates so helm upgrade updates the schema.
  Path from .Values.operator.crdFile (e.g. files/crds/tarantoolqueue.yaml).
*/ -}}
{{- if .Values.crds.install }}
{{- $crdFile := required "operator.crdFile is required" .Values.operator.crdFile -}}
{{- $raw := .Files.Get $crdFile }}
{{- if not $raw }}
{{- fail (printf "missing %s — run make charts-sync-crd" $crdFile) }}
{{- end }}
{{- if and .Values.crds.keep (not (contains "helm.sh/resource-policy: keep" $raw)) }}
{{- $from := "metadata:\n  annotations:\n    controller-gen.kubebuilder.io/version:" -}}
{{- $to := "metadata:\n  annotations:\n    helm.sh/resource-policy: keep\n    controller-gen.kubebuilder.io/version:" -}}
{{- $raw = replace $from $to $raw }}
{{- end }}
{{ $raw }}
{{- end }}
{{- end -}}
