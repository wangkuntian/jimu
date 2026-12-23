{{/* 通用标签 */}}
{{- define "jimu.labels" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/* 选择器标签 */}}
{{- define "jimu.selectorLabels" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/* 地址格式化 */}}
{{- define "jimu.formatAddr" -}}
{{- printf "%s:%d" .host .port -}}
{{- end }}

{{/* 外部 Secret 名称：优先使用 db/rabbitmq/s3 段的 existingSecret，缺省按 release 命名 */}}
{{- define "jimu.existingSecret" -}}
{{- if .Values.db -}}
{{- .Values.db.existingSecret -}}
{{- else if .Values.rabbitmq -}}
{{- .Values.rabbitmq.existingSecret -}}
{{- else if .Values.s3 -}}
{{- index .Values.s3 "existingSecret" -}}
{{- else -}}
{{- printf "%s-secrets" .Release.Name -}}
{{- end -}}
{{- end }}
