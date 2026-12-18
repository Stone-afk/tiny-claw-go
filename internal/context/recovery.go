package session

import "strings"

// RecoveryManager annotates a failed observation without retrying the call.
type RecoveryManager struct{}

func (RecoveryManager) AnalyzeAndInject(toolName, rawError string) string {
	const denied = "停止操作，说明受限操作及所缺权限，不要扩大授权。"
	msg := strings.ToLower(rawError)
	var hint string
	switch toolName {
	case "read_file", "write_file", "edit_file":
		switch {
		case strings.Contains(msg, "permission denied"):
			hint = denied
		case strings.Contains(msg, "no such file or directory"):
			hint = "核对工作目录和文件的相对路径。"
		case toolName == "edit_file" && (strings.Contains(msg, "请重新读取文件") || strings.Contains(msg, "edit target not found")):
			hint = "调用 read_file 重新读取文件，从最新内容中选取真实片段作为 old_text。"
		case toolName == "edit_file" && (strings.Contains(msg, "请补充上下文") || strings.Contains(msg, "ambiguous edit")):
			hint = "在 old_text 两侧补充相邻行，直至能唯一定位目标。"
		}
	case "bash":
		switch {
		case strings.Contains(msg, "bash: canceled"), strings.Contains(msg, "context canceled"):
			return rawError
		case strings.Contains(msg, "bash: timeout"), strings.Contains(msg, "context deadline exceeded"):
			hint = "缩小操作范围，先验证最小步骤。"
		case strings.Contains(msg, "permission denied"):
			hint = denied
		case strings.Contains(msg, "command not found"):
			hint = "核对程序是否存在、程序名是否正确以及可用命令范围。"
		case strings.Contains(msg, "syntax error"):
			hint = "检查命令的引号、括号及参数格式。"
		}
	}
	if hint == "" {
		return rawError
	}
	return rawError + "\n\n[系统救援指南]: " + hint
}
