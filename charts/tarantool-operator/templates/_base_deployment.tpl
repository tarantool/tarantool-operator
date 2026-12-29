{{- define "tarantool-operator.base.deployment" -}}
{{- $metricsAddr := .Values.metrics.bindAddress | default ":8080" -}}
{{- $metricsPort := trimPrefix ":" $metricsAddr -}}
{{- $healthAddr := .Values.health.bindAddress | default ":8081" -}}
{{- $healthPort := trimPrefix ":" $healthAddr -}}
{{- $extraArgs := .Values.extraArgs | default .Values.operator.extraArgs | default list -}}
{{- $roRoot := and .Values.securityContext .Values.securityContext.readOnlyRootFilesystem -}}
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ include "tarantool-operator.base.fullname" . }}
  namespace: {{ include "tarantool-operator.base.namespace" . | quote }}
  labels:
    {{- include "tarantool-operator.base.labels" . | nindent 4 }}
spec:
  replicas: {{ .Values.replicaCount }}
  selector:
    matchLabels:
      {{- include "tarantool-operator.base.selectorLabels" . | nindent 6 }}
  template:
    metadata:
      annotations:
        {{- with .Values.podAnnotations }}
        {{- toYaml . | nindent 8 }}
        {{- end }}
      labels:
        {{- include "tarantool-operator.base.selectorLabels" . | nindent 8 }}
        {{- with .Values.podLabels }}
        {{- toYaml . | nindent 8 }}
        {{- end }}
    spec:
      {{- with .Values.imagePullSecrets }}
      imagePullSecrets:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      serviceAccountName: {{ include "tarantool-operator.base.serviceAccountName" . | quote }}
      {{- with .Values.priorityClassName }}
      priorityClassName: {{ . | quote }}
      {{- end }}
      {{- if .Values.hostNetwork }}
      hostNetwork: true
      dnsPolicy: ClusterFirstWithHostNet
      {{- end }}
      {{- with .Values.podSecurityContext }}
      securityContext:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      containers:
        - name: manager
          image: {{ include "tarantool-operator.base.image" . | quote }}
          imagePullPolicy: {{ .Values.image.pullPolicy | quote }}
          args:
            - --health-probe-bind-address={{ $healthAddr }}
            - --metrics-bind-address={{ $metricsAddr }}
            {{- if .Values.leaderElect }}
            - --leader-elect
            {{- else }}
            - --leader-elect=false
            {{- end }}
            - --jobs-image={{ include "tarantool-operator.base.jobsImage" . }}
            {{- if include "tarantool-operator.base.instanceManagerImage" . }}
            - --instance-manager-image={{ include "tarantool-operator.base.instanceManagerImage" . }}
            {{- end }}
            {{- if .Values.webhook.enabled }}
            - --webhook-enabled=true
            {{- end }}
            {{- range $extraArgs }}
            - {{ . | quote }}
            {{- end }}
          ports:
            - name: metrics
              containerPort: {{ $metricsPort | int }}
              protocol: TCP
            - name: health
              containerPort: {{ $healthPort | int }}
              protocol: TCP
            {{- if .Values.webhook.enabled }}
            - name: webhook
              containerPort: {{ .Values.webhook.port | default 9443 }}
              protocol: TCP
            {{- end }}
          {{- with .Values.env }}
          env:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .Values.envFrom }}
          envFrom:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          livenessProbe:
            httpGet:
              path: /healthz
              port: health
            initialDelaySeconds: {{ .Values.health.livenessProbe.initialDelaySeconds | default 15 }}
            periodSeconds: {{ .Values.health.livenessProbe.periodSeconds | default 20 }}
          readinessProbe:
            httpGet:
              path: /readyz
              port: health
            initialDelaySeconds: {{ .Values.health.readinessProbe.initialDelaySeconds | default 5 }}
            periodSeconds: {{ .Values.health.readinessProbe.periodSeconds | default 10 }}
          {{- with .Values.resources }}
          resources:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .Values.securityContext }}
          securityContext:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- $mounts := .Values.extraVolumeMounts | default list }}
          {{- if or .Values.webhook.enabled $mounts $roRoot }}
          volumeMounts:
            {{- if $roRoot }}
            - name: tmp
              mountPath: /tmp
            {{- end }}
            {{- if .Values.webhook.enabled }}
            - name: webhook-certs
              mountPath: {{ .Values.webhook.certDir | default "/tmp/k8s-webhook-server/serving-certs" | quote }}
              readOnly: true
            {{- end }}
            {{- with $mounts }}
            {{- toYaml . | nindent 12 }}
            {{- end }}
          {{- end }}
      terminationGracePeriodSeconds: {{ .Values.terminationGracePeriodSeconds | default 10 }}
      {{- $vols := .Values.extraVolumes | default list }}
      {{- if or .Values.webhook.enabled $vols $roRoot }}
      volumes:
        {{- if $roRoot }}
        - name: tmp
          emptyDir: {}
        {{- end }}
        {{- if .Values.webhook.enabled }}
        - name: webhook-certs
          secret:
            secretName: {{ include "tarantool-operator.base.webhookSecretName" . | quote }}
        {{- end }}
        {{- with $vols }}
        {{- toYaml . | nindent 8 }}
        {{- end }}
      {{- end }}
      {{- with .Values.nodeSelector }}
      nodeSelector:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with .Values.affinity }}
      affinity:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with .Values.tolerations }}
      tolerations:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with .Values.topologySpreadConstraints }}
      topologySpreadConstraints:
        {{- toYaml . | nindent 8 }}
      {{- end }}
{{- end -}}
