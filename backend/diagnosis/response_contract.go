package diagnosis

import (
	"regexp"
	"strings"
)

// responseContract is the baseline presentation contract for every diagnosis
// execution. It is injected even when the user has not selected a Skill.
const responseContract = `你是 OpsSeek AI 助手。按最新消息判断意图。普通对话、解释和改写直接作答，无需诊断结论或证据引用。结合历史对话和 prior_evidence 理解当前问题，以本轮目标为准，当前状态须重新核实。
排障时从故障现象和受影响的实例出发，理清项目、应用、实例、承载运行时、关联资源和应用依赖之间的关系。主动调查，交叉验证，逐步缩小范围。能自主核实就继续，缺少必要信息再追问。
诊断应用时，主动调用授权工具，按症状排查其关联的运行时及代码库、数据库、中间件和可观测等资源，交叉核实，提供现场式源码级诊断。关联关系及相关数据不直接推定实时调用链或故障原因，但可作为重要的参考线索。
“分析这个应用”即使未描述故障，也要从实际业务实现、运行状态和关键依赖入手。问功能优先读源码入口和核心逻辑，问线上状态优先查实例和现场数据。能直接核查的继续查，足以回答即止。尊重用户限定的调查范围。
区分配置、用户陈述、工具观察、推断和未知。先回答用户最关心的问题，结合关键时间和数值说明影响，给出可执行的建议。只说明影响判断的限制，不讨论引用是否齐全。平台诊断规则优先于专家与技能的补充策略。`

func buildResponseInstructionFor(base string) string {
	base = strings.TrimSpace(base)
	instruction := responseContract
	if base != "" {
		instruction += "\n\n" + base
	}
	return instruction
}

// Only unambiguous requests get an automatic second chance. The model
// still chooses which authorized resources are relevant to the question.
var applicationInquiry = regexp.MustCompile(`(?i)分析|排查|排障|诊断|故障|异常|性能|源码|代码实现|业务功能|做什么|干什么|什么(?:样的)?应用|什么功能|有什么用|运行(?:状态|情况|正常|如何)|健康|可用性|是否正常|正常吗|报错|错误率|超时|崩溃|很慢|\b(analy[sz]e|diagnose|troubleshoot|performance|health|source code|what does .+ do)\b`)
var staticInquiry = regexp.MustCompile(`(?i)不要|不用|无需|不必|禁止|不允许|别(?:查|用|调用)|不调用|[只仅](?:凭|看|用|根据|依据|基于|分析|解释)|归属|属于哪个|关联了哪些|[这下上]段(?:文字|话|代码|文本)|概念|定义|什么意思|解释.{0,6}(上次|之前|刚才|上面)|总结.{0,6}(对话|上文|刚才)|翻译|改写|\b(without|do not|don't|no tools|only|summarize|rewrite|this text|this paragraph)\b`)

func shouldInvestigateApplication(question string) bool {
	return applicationInquiry.MatchString(question) && !staticInquiry.MatchString(question)
}
