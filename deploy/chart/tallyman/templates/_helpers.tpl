{{- define "tallyman.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default .Release.Name .Values.serviceAccount.name -}}
{{- else -}}
{{- default "default" .Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}

{{- define "tallyman.tlsSecretName" -}}
{{- default (printf "%s-tls" .Release.Name) .Values.tls.secretName -}}
{{- end -}}
