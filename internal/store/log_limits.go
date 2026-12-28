package store

import "strings"

const maxDeploymentLogs = 2000
const maxLogBytes = 8192

func boundedLog(message string, sequence int64) string {
	if sequence == maxDeploymentLogs {
		return "[Pushpad: deployment log limit reached]"
	}
	if len(message) > maxLogBytes {
		message = message[:maxLogBytes] + " [truncated]"
	}
	return strings.ToValidUTF8(message, "�")
}
