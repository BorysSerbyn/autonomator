package engine

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func startDetached(cmd *exec.Cmd, logPath string) error {
	if os.Getenv("INVOCATION_ID") != "" {
		if run, err := exec.LookPath("systemd-run"); err == nil {
			args := []string{"--user", "--collect", "--quiet",
				"--unit=" + product.Command + "-update-" + strconv.FormatInt(time.Now().Unix(), 10),
				"--property=StandardOutput=append:" + logPath, "--property=StandardError=append:" + logPath}
			for _, kv := range cmd.Env {
				name, _, _ := strings.Cut(kv, "=")
				if name == DetachedUpdateEnv || name == AutoUpdateEnv || name == "PATH" {
					args = append(args, "--setenv="+kv)
				}
			}
			args = append(append(args, "--"), cmd.Args...)
			unit := exec.Command(run, args...)
			unit.Stdout, unit.Stderr = cmd.Stdout, cmd.Stderr
			return unit.Run()
		}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
