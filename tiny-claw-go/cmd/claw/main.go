package main

import (
	"context"
	"fmt"
	"os"
	"strings"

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
	input := "你好，tiny-claw-go"
	if len(os.Args) > 1 {
		input = strings.Join(os.Args[1:], " ")
	}
	reply, err := claw.Run(context.Background(), input)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(reply)
}
