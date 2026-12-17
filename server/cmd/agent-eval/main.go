// 智能体决策评测矩阵：对多个预置状态分别运行配置中的引擎链路，
// 检查动作是否在允许集合内、数字是否有据，并记录耗时/token，写入 docs/AGENT_EVAL.md。
//
// 用法（配置大模型时包含单轮/ReAct；未配置时只跑规则引擎并明确标注）：
//
//	cd server && ZXQ_LLM_API_KEY=... ZXQ_LLM_BASE_URL=... ZXQ_LLM_MODEL=... \
//	  go run ./cmd/agent-eval
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"knowbr/server/internal/services"
)

func main() {
	out := flag.String("out", filepath.Join("..", "docs", "AGENT_EVAL.md"), "报告输出路径")
	flag.Parse()

	llmCfg := services.LoadLLMConfig()
	client := services.NewLLMClient(llmCfg)
	if client.Available() {
		log.Printf("评测使用大模型：%s", llmCfg.Model)
	} else {
		log.Printf("未配置大模型，评测只运行规则引擎（报告会明确标注）")
	}
	agentCfg := services.LoadAgentConfig()
	fixtures := services.BuildAgentEvalFixtures()
	if len(fixtures) == 0 {
		log.Fatal("没有可用的评测样例")
	}
	report := services.RunAgentEval(context.Background(), client, agentCfg, fixtures)
	body := services.RenderAgentEvalMarkdown(report)
	if err := os.WriteFile(*out, []byte(body), 0o644); err != nil {
		log.Fatalf("写入报告失败：%v", err)
	}
	fmt.Printf("已写入 %s（%d 个状态，%d 条结果）\n", *out, len(report.Fixtures), len(report.Rows))
}
