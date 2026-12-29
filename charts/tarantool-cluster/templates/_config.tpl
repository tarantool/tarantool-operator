{{/*
Renders config hierarchy (go-config tier 2/3).
.indent — spaces before "config:" (2 for spec.config, 4 for spec.tarantool.config).
*/}}
{{- define "tarantool-cluster.configSpec" -}}
{{- $cfg := .config -}}
{{- $indent := int (.indent | default 2) -}}
{{- $child := int (add $indent 2) -}}
{{- $yaml := int (add $indent 4) -}}
{{- with $cfg }}
{{ repeat $indent " " }}config:
{{- with .global }}
{{ repeat $child " " }}global:
{{ toYaml . | nindent $yaml }}
{{- end }}
{{- with .groups }}
{{ repeat $child " " }}groups:
{{ toYaml . | nindent $yaml }}
{{- end }}
{{- with .replicasets }}
{{ repeat $child " " }}replicasets:
{{ toYaml . | nindent $yaml }}
{{- end }}
{{- with .instances }}
{{ repeat $child " " }}instances:
{{ toYaml . | nindent $yaml }}
{{- end }}
{{- with .document }}
{{ repeat $child " " }}document:
{{ toYaml . | nindent $yaml }}
{{- end }}
{{- end }}
{{- end }}
