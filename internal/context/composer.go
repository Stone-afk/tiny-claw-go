package session

import (
	"os"

	"github.com/stone/tiny-claw-go/internal/prompt"
	"github.com/stone/tiny-claw-go/internal/schema"
)

const planInstructions = `
此工作区只承载一个任务。用工具检查根目录，以最新文件为准。
两份都缺失时先写 PLAN.md（目标、约束、验收标准），再写 TODO.md（有序复选框）。
都有时先读两份，保留计划、已完成项和人工修改。仅有一份时先读原件并核对已有产物，只补缺失文件。
按最新待办从首个未完成项继续，先核对已有产物，符合就补验，避免重做。验收通过才用 edit_file 唯一匹配并仅勾选当前项（[ ] 改为 [x]），成功后再继续。全部完成则报告验证结果。
状态未知、读取失败、内容不全、证据冲突或有歧义时停止并说明，不能推定缺失或覆盖原件。验收或编辑失败时保留未勾选状态并报告原因。`

func BuildPrompt(dir string, planMode bool) schema.Message {
	msg := prompt.Build(dir)
	if !planMode {
		return msg
	}
	plan, todo := "未知", "未知"
	if info, err := os.Lstat(dir); err == nil && info.IsDir() {
		if root, err := os.OpenRoot(dir); err == nil {
			defer root.Close()
			plan, todo = recordState(root, "PLAN.md"), recordState(root, "TODO.md")
		}
	}
	msg.Content += "\n\n计划模式启动快照：PLAN.md=" + plan + "，TODO.md=" + todo + planInstructions
	return msg
}

func recordState(root *os.Root, name string) string {
	info, err := root.Lstat(name)
	switch {
	case os.IsNotExist(err):
		return "缺失"
	case err == nil && info.Mode().IsRegular():
		return "存在"
	default:
		return "未知"
	}
}
