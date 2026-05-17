package discovery

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestTmpLiveEcosystem(t *testing.T) {
	remote, err := searchMCPRegistry("jira", 3)
	fmt.Println("registry_err:", err, "count:", len(remote))
	for _, item := range remote {
		fmt.Println(" mcp:", item.Name, "|", item.InstallHint)
	}

	home, _ := os.UserHomeDir()
	local := scanSkillRoot(filepath.Join(home, ".claude", "skills"), "claude", "", 10)
	fmt.Println("claude skills:", len(local))
	trae := scanSkillRoot(filepath.Join(home, ".trae-cn", "plugins"), "trae", "pdf", 5)
	fmt.Println("trae pdf skills:", len(trae))
	for _, item := range trae {
		fmt.Println(" skill:", item.Name, "|", item.Path)
	}
}
