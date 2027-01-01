{{- define "opsseek.name" -}}opsseek{{- end }}
{{- define "opsseek.fullname" -}}{{ printf "%s-opsseek" .Release.Name | trunc 63 | trimSuffix "-" }}{{- end }}
{{- define "opsseek.labels" -}}
app.kubernetes.io/name: {{ include "opsseek.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version }}
{{- end }}
{{- define "opsseek.selectorLabels" -}}
app.kubernetes.io/name: {{ include "opsseek.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}
{{- define "opsseek.image" -}}
{{- $root := .root | default . -}}
{{- $component := "app" -}}
{{- if $root.Values.image.digest -}}
{{ printf "%s-%s@%s" $root.Values.image.repository $component $root.Values.image.digest }}
{{- else -}}
{{ printf "%s-%s:%s" $root.Values.image.repository $component (default $root.Chart.AppVersion $root.Values.image.tag) }}
{{- end -}}
{{- end }}
{{- define "opsseek.podSecurityContext" -}}
runAsNonRoot: true
runAsUser: 65532
runAsGroup: 65532
fsGroup: 65532
seccompProfile:
  type: RuntimeDefault
{{- end }}
{{- define "opsseek.containerSecurityContext" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities:
  drop: ["ALL"]
{{- end }}
{{- define "opsseek.commonEnv" -}}
- name: OPSK_ENVIRONMENT
  value: production
- name: OPSK_LOG_FORMAT
  value: json
- name: OPSK_LOG_HEALTH_IGNORE
  value: {{ .Values.logHealthIgnore | quote }}
- name: OPSK_BASE_PATH
  value: {{ .Values.basePath | quote }}
- name: OPSK_COOKIE_SECURE
  value: "true"
- name: OPSK_TRUSTED_PROXIES
  value: {{ .Values.trustedProxies | quote }}
- name: OPSK_CACHE_BACKEND
  value: {{ .Values.cacheBackend | quote }}
- name: OPSK_STORAGE_BACKEND
  value: {{ .Values.storageBackend | quote }}
- name: OPSK_STORAGE_S3_PROVIDER
  value: {{ .Values.storageS3Provider | quote }}
- name: OPSK_REPOSITORY_CACHE_ROOT
  value: {{ .Values.repositoryCacheRoot | quote }}
- name: OPSK_REPOSITORY_CACHE_MAX_SIZE
  value: {{ .Values.repositoryCacheMaxSize | quote }}
- name: OPSK_REPOSITORY_TIMEOUT
  value: {{ .Values.repositoryTimeout | quote }}
- name: OPSK_OTEL_ENDPOINT
  value: {{ .Values.otelExporterEndpoint | quote }}
- name: OPSK_OTEL_HEADERS
  value: {{ .Values.otelExporterHeaders | default "" | quote }}
- name: OPSK_OTEL_CAPTURE_CONTENT
  value: {{ .Values.otelCaptureContent | default "" | quote }}
- name: OPSK_ENGINE_MAX_CONCURRENCY
  value: {{ .Values.engine.maxConcurrency | quote }}
- name: OPSK_HISTORY_MODE
  value: {{ .Values.historyRetention.mode | quote }}
- name: OPSK_HISTORY_HOUR_UTC
  value: {{ .Values.historyRetention.hourUTC | quote }}
- name: OPSK_HISTORY_BATCH
  value: {{ .Values.historyRetention.batch | quote }}
- name: OPSK_HISTORY_DEBUG_DAYS
  value: {{ .Values.historyRetention.debugDays | quote }}
- name: OPSK_HISTORY_CREDENTIAL_DAYS
  value: {{ .Values.historyRetention.credentialDays | quote }}
- name: OPSK_HISTORY_JOB_DAYS
  value: {{ .Values.historyRetention.jobDays | quote }}
- name: OPSK_MQ_POLL_INTERVAL
  value: {{ .Values.messageQueue.pollInterval | quote }}
- name: OPSK_MQ_BACKEND
  value: {{ .Values.messageQueue.backend | quote }}
{{- if eq .Values.messageQueue.backend "nats" }}
{{- if and (not .Values.nats.enabled) (not .Values.nats.url) }}
{{- fail "nats.enabled must be true or nats.url must be set when messageQueue.backend=nats" }}
{{- end }}
- name: OPSK_NATS_URL
  value: {{ default (printf "nats://%s-nats:4222" (include "opsseek.fullname" .)) .Values.nats.url | quote }}
- name: OPSK_NATS_PREFIX
  value: {{ default (include "opsseek.fullname" .) .Values.nats.prefix | quote }}
{{- end }}
{{- end }}
