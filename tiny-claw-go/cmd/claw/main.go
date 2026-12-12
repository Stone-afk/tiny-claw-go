package main

import (
	"context"
	"fmt"
	"os"

	"github.com/stone/tiny-claw-go/internal/engine"
	"github.com/stone/tiny-claw-go/internal/provider"
	"github.com/stone/tiny-claw-go/internal/tools"
)

func main() {
	fmt.Println("tiny-claw-go 启动")
	claw := engine.Engine{
		Provider: provider.LocalEcho{},
		Tools: tools.Registry{
			"echo": {
				Description: "返回输入的文本",
				Run: func(_ context.Context, input string) (string, error) {
					return input, nil
				},
			},
		},
	}
	reply, err := claw.Run(context.Background(), "你好，tiny-claw-go")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(reply)
}
