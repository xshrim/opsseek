package builtin

import (
	"archive/zip"
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"

	"opsseek/backend/skill"
)

//go:embed all:packages
var packageFiles embed.FS

// Packages returns the platform's standard skills after running the same
// parser and validation used for uploaded skill archives. Each resource source
// document becomes separate diagnosis and inspection packages so that
// question-driven investigation never shares a task contract with scheduled
// checks.
func Packages() ([]skill.Package, error) {
	entries, err := fs.ReadDir(packageFiles, "packages")
	if err != nil {
		return nil, fmt.Errorf("read built-in skills: %w", err)
	}
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		source, readErr := packageFiles.ReadFile(path.Join("packages", entry.Name(), "SKILL.md"))
		if readErr != nil {
			if strings.Contains(readErr.Error(), "file does not exist") {
				continue
			}
			return nil, fmt.Errorf("read built-in skill %s: %w", entry.Name(), readErr)
		}
		document, parseErr := skill.ParseDocument(source)
		if parseErr != nil {
			return nil, fmt.Errorf("parse built-in skill %s: %w", entry.Name(), parseErr)
		}
		for _, layer := range []string{"diagnosis", "inspection"} {
			name := strings.TrimSuffix(document.FrontMatter.Name, "-builtin") + "-" + layer + "-builtin"
			entry, createErr := writer.Create(path.Join(name, "SKILL.md"))
			if createErr != nil {
				return nil, createErr
			}
			if _, writeErr := entry.Write(layeredDocument(document, layer)); writeErr != nil {
				return nil, writeErr
			}
		}
		if strings.TrimSuffix(document.FrontMatter.Name, "-builtin") == document.FrontMatter.Name {
			return nil, fmt.Errorf("built-in skill name must end in -builtin: %s", document.FrontMatter.Name)
		}
	}
	if err = writer.Close(); err != nil {
		return nil, err
	}
	packages, err := skill.ParsePackages("opsseek-builtins.zip", archive.Bytes())
	if err != nil {
		return nil, fmt.Errorf("parse built-in skills: %w", err)
	}
	return packages, nil
}

func layeredDocument(source skill.ParsedDocument, layer string) []byte {
	base := strings.TrimSuffix(source.FrontMatter.Name, "-builtin")
	display := strings.TrimSpace(source.FrontMatter.Metadata["display"])
	if display == "" {
		display = source.FrontMatter.Name
	}
	display = strings.ReplaceAll(strings.TrimSuffix(display, " 运维"), " ", "")
	purpose := "诊断"
	description := source.FrontMatter.Description
	body := diagnosisBody(display, source.Body)
	if layer == "inspection" {
		purpose = "巡检"
		description = fmt.Sprintf("对 %s 执行只读、可重复的健康巡检，输出覆盖范围、风险分级与未覆盖项。", display)
		body = inspectionBody(display, source.Body)
	}
	license := source.FrontMatter.License
	if license == "" {
		license = "MIT"
	}
	allowedTools := ""
	if source.FrontMatter.AllowedTools != nil {
		allowedTools = *source.FrontMatter.AllowedTools
	}
	return []byte(fmt.Sprintf("---\nname: %s-%s-builtin\ndescription: %s\nmetadata:\n  display: %s\n  version: %s\n  objects: %s\n  tags: %s\nlicense: %s\ncompatibility: %s\nallowed-tools: %s\n---\n\n%s\n",
		base,
		layer,
		yamlScalar(description),
		yamlScalar(display+purpose),
		yamlScalar(source.FrontMatter.Metadata["version"]),
		yamlScalar(source.FrontMatter.Metadata["objects"]),
		yamlScalar(layerTags(source.FrontMatter.Metadata["tags"], purpose)),
		yamlScalar(license),
		yamlScalar(source.FrontMatter.Compatibility),
		yamlScalar(allowedTools),
		body,
	))
}

func yamlScalar(value string) string { return strconv.Quote(strings.TrimSpace(value)) }

func layerTags(raw, purpose string) string {
	ignored := map[string]bool{"诊断": true, "巡检": true, "报告": true, "优化": true, "监控": true, "维护": true}
	tags := []string{purpose}
	seen := map[string]bool{purpose: true}
	for _, tag := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '，' }) {
		tag = strings.TrimSpace(tag)
		if tag == "" || ignored[tag] || seen[tag] {
			continue
		}
		seen[tag] = true
		tags = append(tags, tag)
	}
	return strings.Join(tags, ",")
}

func diagnosisBody(display, source string) string {
	return fmt.Sprintf(`# %s 诊断

## 1. 目标与适用范围

- **核心目标**：基于已授权的只读证据定位 %s 的异常范围、可能根因与验证路径。
- **适用场景**：故障排查、事件后的补充调查、性能或可用性异常分析。
- **非适用边界**：本技能不执行变更、删除、重启或修复；缺少证据时应明确结论边界，不能以推测替代事实。

### 资源专属范围

%s

## 2. 安全与执行红线

1. **权限边界**：仅使用当前任务已授权的只读工具；高风险变更仅可作为建议，不能直接执行。
2. **敏感信息保护**：不得输出密码、Token、私钥、连接凭据或超出诊断所需的业务数据。
3. **失败降级**：单项工具不可用、权限不足或结果截断时，记录原因并继续其他可用证据收集。

## 3. 输入与输出约定

- **输入参数（可选）**：“target”指定实例、对象或应用范围；“mode”指定调查深度；未提供时按当前资源与应用绑定缩小范围。
- **输出交付物**：结构化 Markdown 诊断报告，至少包含结论、证据、影响范围、未验证项与下一步建议。

## 4. 标准执行工作流

1. **前置探活与范围确认**：确认目标、授权工具和关联对象；无法自动推断关键范围时向用户确认。
2. **核心取证与数据收集**：先采集可达性和当前状态，再按问题线索逐步读取最小必要证据。
3. **诊断关联与分级判定**：区分快照、累计统计、配置关系和实时事实，避免把相关性直接写成因果。
4. **结果校验与报告输出**：核对证据、时间窗口和不确定性，按统一模板输出。

### 资源专属调查路径

%s

### 工具使用与证据边界

%s

%s

## 5. 判定规则与参考映射

| 检查维度 | 可确认结论 | 需要警惕的信号 | 严重信号 | 常见根因方向 |
| :--- | :--- | :--- | :--- | :--- |
| 可达性与基础状态 | 已由实时只读证据验证 | 间歇失败、数据缺失或权限受限 | 持续不可达或关键能力不可用 | 网络、认证、服务状态、依赖异常 |
| 性能与容量 | 指标与时间窗口明确 | 明显偏离基线或持续增长 | 影响服务可用性、积压或资源耗尽 | 负载、配置、锁竞争、容量规划 |
| 关联对象 | 绑定关系与查询对象一致 | 目标范围不完整或共享资源难归因 | 关键对象无法验证且存在异常线索 | 配置漂移、依赖故障、对象定位错误 |

## 6. 输出报告模板

### 核心结论
- **整体状态**：“正常” / “存在隐患” / “需立即处理”
- **一句话摘要**：说明最关键的已验证发现。

### 异常与风险明细
- **[严重程度] 问题标题**：现象与指标、可能根因、影响范围与证据限制。

### 关键数据 / 执行摘要
- 列出查询范围、采集时间、关键指标和未覆盖项。

### 下一步建议
1. **立即处理（高优先级）**：给出可执行的排查或止血建议。
2. **长期优化（中低优先级）**：给出预防、监控或配置优化建议。

### 原资源报告口径

%s`, display, display, sourceSection(source, "适用范围"), sourceSection(source, "调查路径"), sourceSection(source, "工具协同"), sourceSection(source, "证据边界"), sourceSection(source, "报告口径"))
}

func inspectionBody(display, source string) string {
	return fmt.Sprintf(`# %s 巡检

## 1. 目标与适用范围

- **核心目标**：在固定范围和时间窗口内，对 %s 执行可重复的只读健康检查，输出风险分级与覆盖边界。
- **适用场景**：定时巡检、范围巡检、上线前健康核验和周期性风险报告。
- **非适用边界**：本技能不执行修复或变更；没有可验证证据的检查项必须标记为未覆盖，不能判为正常。

### 资源专属范围

%s

## 2. 安全与执行红线

1. **权限边界**：只调用已授权的只读工具；不执行写入、删除、重启、配置调整或有副作用的探测。
2. **敏感信息保护**：报告只保留诊断所需的摘要，不输出凭据、Token、私钥或敏感业务内容。
3. **失败降级**：单项检查失败、超时或权限不足时记录未覆盖原因，继续完成其他可用检查。

## 3. 输入与输出约定

- **输入参数（可选）**：“target”指定实例、应用或对象范围；“threshold”指定已确认的业务阈值；未提供时仅使用本技能可证明的通用信号。
- **输出交付物**：结构化 Markdown 巡检报告，必须包含范围、采集窗口、检查项、事件级别、未覆盖项和建议。

## 4. 标准执行工作流

1. **前置探活与信息采集**：确认资源可达、工具可用、巡检范围和关联对象。
2. **核心检查**：按固定顺序采集基础健康、关键对象、性能/容量及异常线索。
3. **分级判定**：将每项标为“正常”、“提示”、“警告”、“严重”或“未覆盖”；未覆盖不计为正常。
4. **结果校验与报告输出**：复核采集窗口、阈值来源和统计口径，再生成事件与建议。

### 资源专属巡检要点

%s

## 5. 判定规则与参考映射

| 检查项 / 维度 | 正常标准 | 提示 | 警告 | 严重 | 常见根因方向 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| 连通性与基础能力 | 在巡检窗口可验证且响应正常 | 偶发失败或部分能力不可用 | 持续失败、关键数据不可读取 | 目标不可达或关键能力全面不可用 | 网络、认证、服务状态、依赖异常 |
| 性能、容量或积压 | 指标在已确认基线内 | 接近阈值或趋势恶化 | 超出警告阈值或持续异常 | 超出严重阈值且影响可用性 | 负载、配置、锁竞争、容量不足 |
| 关键对象与依赖 | 所需对象可定位且状态符合预期 | 范围不完整或证据不足 | 关键对象异常或风险持续存在 | 关键对象不可用或业务影响明确 | 配置漂移、依赖故障、对象缺失 |

> 未配置或未经业务确认的数值阈值，只能作为趋势和风险线索，不得伪造精确阈值。

## 6. 输出报告模板

### 核心结论
- **整体状态**：“正常” / “存在隐患” / “需立即处理”
- **一句话摘要**：概括当前巡检范围内最重要的已验证发现。

### 异常与风险明细
- **[严重程度] 问题标题**：现象与指标、可能根因、影响范围、阈值来源或证据限制。

### 关键数据 / 执行摘要
- 列出巡检范围、时间窗口、已完成检查、未覆盖项和事件数量。

### 下一步建议
1. **立即处理（高优先级）**：说明需优先核实或止血的风险。
2. **长期优化（中低优先级）**：说明阈值补充、监控完善或自动化改进方向。

### 原资源报告口径

%s`, display, display, sourceSection(source, "适用范围"), sourceSection(source, "巡检要点"), sourceSection(source, "报告口径"))
}

func sourceSection(body, heading string) string {
	marker := "\n## " + heading + "\n"
	start := strings.Index(body, marker)
	if start < 0 {
		return "未提供资源专属说明；应在执行时明确记录覆盖边界。"
	}
	start += len(marker)
	end := strings.Index(body[start:], "\n## ")
	if end < 0 {
		return strings.TrimSpace(body[start:])
	}
	return strings.TrimSpace(body[start : start+end])
}
