{{/*
  podTemplate.spec with role placement (global + per-role), resources and the per-role pod extras
  (initContainers, containers as sidecars, volumes, volumeMounts and env for the tarantool container).
  Usage: {{- include "tarantool-cluster.rolePodTemplate" (dict "v" $v "role" "storage") }}
*/}}
{{- define "tarantool-cluster.rolePodTemplate" -}}
{{- $v := .v -}}
{{- $role := .role -}}
{{- $vals := (index $v "root").Values -}}
{{- $extras := index $vals $role | default dict -}}
{{- $ns := index $v (printf "%sNS" $role) | default dict -}}
{{- $tol := index $v (printf "%sTol" $role) | default list -}}
{{- $aff := index $v (printf "%sAff" $role) | default dict -}}
{{- $res := index $v (printf "%sRes" $role) | default dict -}}
{{- $hasPlacement := or (not (empty $ns)) (not (empty $tol)) (not (empty $aff)) -}}
{{- $hasApp := or (not (empty $res)) (not (empty $extras.env)) (not (empty $extras.volumeMounts)) -}}
{{- $hasExtras := or (not (empty $extras.initContainers)) (not (empty $extras.containers)) (not (empty $extras.volumes)) -}}
{{- range $c := $extras.containers -}}
{{- if eq $c.name "tarantool" -}}
{{- fail (printf "%s.containers: the name \"tarantool\" is reserved for the application container, use %s.env, %s.volumeMounts and resources" $role $role $role) -}}
{{- end -}}
{{- end -}}
{{- if or $hasPlacement $hasApp $hasExtras -}}
podTemplate:
  spec:
{{- if not (empty $ns) }}
    nodeSelector:
{{- toYaml $ns | nindent 6 }}
{{- end }}
{{- if not (empty $tol) }}
    tolerations:
{{- toYaml $tol | nindent 6 }}
{{- end }}
{{- if not (empty $aff) }}
    affinity:
{{- toYaml $aff | nindent 6 }}
{{- end }}
{{- with $extras.initContainers }}
    initContainers:
{{- toYaml . | nindent 6 }}
{{- end }}
{{- with $extras.volumes }}
    volumes:
{{- toYaml . | nindent 6 }}
{{- end }}
{{- if or $hasApp $hasPlacement $hasExtras }}
    containers:
      - name: tarantool
{{- if not (empty $res) }}
        resources:
{{- toYaml $res | nindent 10 }}
{{- end }}
{{- with $extras.env }}
        env:
{{- toYaml . | nindent 10 }}
{{- end }}
{{- with $extras.volumeMounts }}
        volumeMounts:
{{- toYaml . | nindent 10 }}
{{- end }}
{{- with $extras.containers }}
{{- toYaml . | nindent 6 }}
{{- end }}
{{- end }}
{{- end -}}
{{- end -}}
