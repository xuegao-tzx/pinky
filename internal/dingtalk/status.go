package dingtalk

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SkillCheckSummary reads skill-check.json and returns a short status string.
func SkillCheckSummary(dataDir string) string {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return "未找到 Pinky 数据目录。"
	}
	b, err := os.ReadFile(filepath.Join(dataDir, "skill-check.json"))
	if err != nil {
		return "尚未运行 Skill 就绪检查。"
	}
	var rep struct {
		At      time.Time `json:"at"`
		Summary string    `json:"summary"`
		Model   string    `json:"model"`
		Items   []struct {
			Status string `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal(b, &rep); err != nil {
		return "就绪检查数据无法解析。"
	}
	ready, blocked, failed := 0, 0, 0
	for _, it := range rep.Items {
		switch it.Status {
		case "ready", "pass":
			ready++
		case "blocked", "issues":
			blocked++
		case "failed":
			failed++
		}
	}
	when := rep.At.Format("2006-01-02 15:04")
	line := fmt.Sprintf("Skill 就绪（%s）：%d ready，%d blocked，%d failed。", when, ready, blocked, failed)
	if s := strings.TrimSpace(rep.Summary); s != "" {
		line += "\n" + s
	}
	if m := strings.TrimSpace(rep.Model); m != "" {
		line += "\nmodel: " + m
	}
	return line
}