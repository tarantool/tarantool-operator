{{/*
  Resolve scheduling/persistence/resources from values.
  Topology counts come only from config.groups (tier 2).
*/}}
{{- define "tarantool-cluster.resolveRoles" -}}
{{- $root := .root -}}
{{- $vals := $root.Values -}}
{{- $s := $vals.storage | default dict -}}
{{- $r := $vals.router | default dict -}}
{{- $place := $vals.placement | default dict -}}
{{- $persist := $vals.persistence | default dict -}}
{{- $res := $vals.resources | default dict -}}
{{- $sp := $s.persistence | default dict -}}
{{- $wal := $sp.wal | default $persist.wal | default dict -}}
{{- $globalNS := $place.nodeSelector | default (dig "global" "nodeSelector" dict $place) | default dict -}}
{{- $globalTol := $place.tolerations | default (dig "global" "tolerations" list $place) | default list -}}
{{- $globalAff := $place.affinity | default (dig "global" "affinity" dict $place) | default dict -}}
{{- $cfg := $vals.config | default dict -}}
{{- $stRS := dig "groups" "storages" "replicasets" dict $cfg -}}
{{- $rtRS := dig "groups" "routers" "replicasets" dict $cfg -}}
{{- $shards := 1 -}}
{{- $rf := 1 -}}
{{- if gt (len $stRS) 0 -}}
{{- $shards = len $stRS -}}
{{- range $_, $rs := $stRS -}}
{{- $inst := dig "instances" dict $rs -}}
{{- if gt (len $inst) $rf -}}
{{- $rf = len $inst -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $routers := 1 -}}
{{- $routerRF := 1 -}}
{{- if gt (len $rtRS) 0 -}}
{{- $routers = len $rtRS -}}
{{- range $_, $rs := $rtRS -}}
{{- $inst := dig "instances" dict $rs -}}
{{- if gt (len $inst) $routerRF -}}
{{- $routerRF = len $inst -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $_ := set . "shards" ($shards | int) -}}
{{- $_ := set . "rf" ($rf | int) -}}
{{- $_ := set . "routers" ($routers | int) -}}
{{- $_ := set . "routerRF" ($routerRF | int) -}}
{{- $_ := set . "wal" $wal -}}
{{- if hasKey $persist "dataSize" -}}
{{- $_ := set . "dataSize" $persist.dataSize -}}
{{- else -}}
{{- $_ := set . "dataSize" ($sp.dataSize | default "1Gi") -}}
{{- end -}}
{{- if hasKey $persist "storageClassName" -}}
{{- $_ := set . "storageClassName" $persist.storageClassName -}}
{{- else -}}
{{- $_ := set . "storageClassName" ($sp.storageClassName | default "") -}}
{{- end -}}
{{- $_ := set . "globalNS" $globalNS -}}
{{- $_ := set . "globalTol" $globalTol -}}
{{- $_ := set . "globalAff" $globalAff -}}
{{- if hasKey $res "storage" -}}
{{- $_ := set . "storageRes" $res.storage -}}
{{- else -}}
{{- $_ := set . "storageRes" ($s.resources | default dict) -}}
{{- end -}}
{{- $_ := set . "storageTL" ($s.templateLabels | default (dig "storage" "templateLabels" dict $place) | default dict) -}}
{{- $_ := set . "storageTA" ($s.templateAnnotations | default (dig "storage" "templateAnnotations" dict $place) | default dict) -}}
{{- $_ := set . "storageSTL" ($s.shardTemplateLabels | default (dig "storage" "shardTemplateLabels" dict $place) | default dict) -}}
{{- $_ := set . "storageSTA" ($s.shardTemplateAnnotations | default (dig "storage" "shardTemplateAnnotations" dict $place) | default dict) -}}
{{- $_ := set . "storageNS" ($s.nodeSelector | default (dig "storage" "nodeSelector" dict $place) | default $globalNS) -}}
{{- $_ := set . "storageTol" ($s.tolerations | default (dig "storage" "tolerations" list $place) | default $globalTol) -}}
{{- $_ := set . "storageAff" ($s.affinity | default (dig "storage" "affinity" dict $place) | default $globalAff) -}}
{{- if hasKey $res "router" -}}
{{- $_ := set . "routerRes" $res.router -}}
{{- else -}}
{{- $_ := set . "routerRes" ($r.resources | default dict) -}}
{{- end -}}
{{- $_ := set . "routerTL" ($r.templateLabels | default (dig "router" "templateLabels" dict $place) | default dict) -}}
{{- $_ := set . "routerTA" ($r.templateAnnotations | default (dig "router" "templateAnnotations" dict $place) | default dict) -}}
{{- $_ := set . "routerNS" ($r.nodeSelector | default (dig "router" "nodeSelector" dict $place) | default $globalNS) -}}
{{- $_ := set . "routerTol" ($r.tolerations | default (dig "router" "tolerations" list $place) | default $globalTol) -}}
{{- $_ := set . "routerAff" ($r.affinity | default (dig "router" "affinity" dict $place) | default $globalAff) -}}
{{- end -}}
