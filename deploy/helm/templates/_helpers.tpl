{{/* 通用命名 */}}
{{- define "go-stress.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "go-stress.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name (include "go-stress.name" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{/* 选择器标签：一旦上线不可再改，否则 Deployment 无法原地升级 */}}
{{- define "go-stress.selectorLabels" -}}
app.kubernetes.io/name: {{ include "go-stress.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "go-stress.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "go-stress.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{/* Master 的 Service 名：Slave 经它注册，主备切换对 Slave 透明 */}}
{{- define "go-stress.masterService" -}}
{{- printf "%s-master" (include "go-stress.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "go-stress.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default (printf "%s-master" (include "go-stress.fullname" .)) .Values.serviceAccount.name -}}
{{- else -}}
{{- default "default" .Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}

{{/* 令牌 Secret 名：优先使用用户自建 Secret */}}
{{- define "go-stress.apiSecretName" -}}
{{- if .Values.master.existingSecret -}}
{{- .Values.master.existingSecret -}}
{{- else -}}
{{- printf "%s-api" (include "go-stress.fullname" .) -}}
{{- end -}}
{{- end -}}

{{/* 报告产物 PVC 名：优先使用已有 PVC */}}
{{- define "go-stress.runsClaim" -}}
{{- if .Values.master.persistence.existingClaim -}}
{{- .Values.master.persistence.existingClaim -}}
{{- else -}}
{{- printf "%s-runs" (include "go-stress.fullname" .) -}}
{{- end -}}
{{- end -}}
