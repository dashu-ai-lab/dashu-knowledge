package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// flagCheckConfig 是只校验不监听的可复验入口，不产生放行证据。
const flagCheckConfig = "--check-config"

// checkConfig 输出带已登记错误码与描述的校验结论；通过只证明可装配。
func checkConfig() int {
	cfg := Load()
	if err := cfg.Validate(); err != nil {
		fmt.Fprintln(os.Stderr, "启动配置不合法:", err)
		return 1
	}
	fmt.Println("配置校验通过:", cfg.Mode)
	return 0
}

// main 是唯一组合根：先校验配置，再装配端口与单一监听；配置不合法直接退出。
func main() {
	if len(os.Args) > 1 && os.Args[1] == flagCheckConfig {
		os.Exit(checkConfig())
	}
	cfg := Load()
	if err := cfg.Validate(); err != nil {
		fmt.Fprintln(os.Stderr, "启动配置不合法:", err)
		os.Exit(1)
	}
	if err := platform.ConfigureLog(cfg.LogLevel); err != nil {
		fmt.Fprintln(os.Stderr, "日志等级不合法:", err)
		os.Exit(1)
	}
	mux, err := assemble(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "装配失败:", err)
		os.Exit(1)
	}
	server := &http.Server{Addr: cfg.ListenAddress, Handler: platform.WithMethodPolicy(mux),
		ReadHeaderTimeout: cfg.UpstreamTimeout}
	if err = server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, "监听失败:", fmt.Errorf("%w: %w", specconst.Internal, err))
		os.Exit(1)
	}
}
