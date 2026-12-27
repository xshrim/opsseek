import { describe, expect, it } from 'vitest';
import {
  normalizeDiagnosisMarkdown,
  renderDiagnosisMarkdown
} from './diagnosisMarkdown';

describe('diagnosis markdown rendering', () => {
  it.each([
    ['当前**状态：**异常', '状态：'],
    ['出现**（连接超时）**错误', '（连接超时）'],
    ['**CPU (90%)**超标', 'CPU (90%)']
  ])('renders emphasis adjacent to CJK punctuation in %s', (source, label) => {
    expect(renderDiagnosisMarkdown(source)).toContain(
      `<strong>${label}</strong>`
    );
  });

  it('keeps asterisks literal in inline and fenced code, including nested lists', () => {
    const source =
      '- **状态：**异常\n\n  ```text\n  **literal**\n  ```\n\n`**inline**`';
    const html = renderDiagnosisMarkdown(source);
    expect(html).toContain('<strong>状态：</strong>异常');
    expect(html).toContain('class="diagnosis-code-block"');
    expect(html).toContain('>**literal**</code>');
    expect(html).toContain('<code>**inline**</code>');
  });

  it.each(['', '- ', '1. ', '- 上级\n  - '])(
    'renders inline formatting with prefix %s',
    (prefix) => {
      const html = renderDiagnosisMarkdown(prefix + '`智能诊断平台`，**abc**');
      expect(html).toContain('<code>智能诊断平台</code>，<strong>abc</strong>');
    }
  );

  it('shortens only the evidence label and leaves code examples literal', () => {
    const id = '1a2e5073-0987-4321-bcde-012345678901';
    const html = renderDiagnosisMarkdown(
      `- **结论**[evidence:${id}]\n- \`[evidence:example]\``,
      { citations: { [id]: { title: '运行日志' } } }
    );
    expect(html).toContain('<strong>结论</strong><a ');
    expect(html).toContain('data-tooltip="证据: 1a2e5073"');
    expect(html).toContain('aria-label="证据: 1a2e5073"');
    expect(html).toContain(`href="#evidence-${id}"`);
    expect(html).toContain(`data-evidence-id="${id}"`);
    expect(html).toContain('<code>[evidence:example]</code>');
  });

  it('keeps citations next to the relevant phrase inside a paragraph', () => {
    const html = renderDiagnosisMarkdown(
      '高峰耗时 **20 ms**[evidence:ev-1]，低于手册阈值[knowledge:kb-1]。继续看队列。\n\n建议先观察。'
    );
    expect(html).toContain('<strong>20 ms</strong><a ');
    expect(html).toContain('>证</a>，低于手册阈值<a ');
    expect(html).toContain('>知</a>。继续看队列。</p>');
    expect(html).toContain('<p>建议先观察。</p>');
  });

  it('renders a standard heading and paragraph without rewriting the source', () => {
    const source = '## 结论\n\n当前运行正常。';
    expect(normalizeDiagnosisMarkdown(source)).toBe(source);
    expect(renderDiagnosisMarkdown(source)).toContain('<h2>结论</h2>');
    expect(renderDiagnosisMarkdown(source)).toContain('<p>当前运行正常。</p>');
  });

  it('renders a completed heading even when the answer is still a prefix', () => {
    const prefix = '## 结论\n\n当前运行';
    const html = renderDiagnosisMarkdown(prefix);
    expect(html).toContain('<h2>结论</h2>');
    expect(html).toContain('<p>当前运行</p>');
  });

  it('does not guess a heading from malformed provider text', () => {
    const source = '##结论当前运行正常。';
    expect(normalizeDiagnosisMarkdown(source)).toBe(source);
    expect(renderDiagnosisMarkdown(source)).not.toContain('<h2>');
    expect(renderDiagnosisMarkdown(source)).toContain('##结论当前运行正常。');
  });

  it('keeps incomplete markdown source unchanged', () => {
    const source = '```sql\nSELECT 1;';
    expect(normalizeDiagnosisMarkdown(source)).toBe(source);
    expect(renderDiagnosisMarkdown(source)).toContain('SELECT');
  });

  it('renders evidence and knowledge references as small source markers', () => {
    const trusted = renderDiagnosisMarkdown('结论 [evidence:ev-1]', {
      citations: {
        'ev-1': { title: '运维手册', href: 'https://docs.example/runbook' }
      }
    });
    expect(trusted).toContain('diagnosis-citation-evidence');
    expect(trusted).toContain('>证</a>');
    expect(trusted).toContain('href="#evidence-ev-1"');
    expect(trusted).not.toContain(' title=');

    const knowledge = renderDiagnosisMarkdown('结论 [knowledge:kb-1]', {
      citations: {
        'kb-1': {
          title: '运维手册',
          href: 'https://docs.example/runbook',
          kind: 'knowledge'
        }
      }
    });
    expect(knowledge).toContain('diagnosis-citation-knowledge');
    expect(knowledge).toContain('>知</a>');
    expect(knowledge).toContain('href="https://docs.example/runbook"');

    const unsafe = renderDiagnosisMarkdown('[evidence:ev-2]', {
      citations: { 'ev-2': { title: '来源', href: 'javascript:alert(1)' } }
    });
    expect(unsafe).not.toContain('javascript:');
    expect(unsafe).toContain('href="#evidence-ev-2"');
  });

  it('renders completed fenced code with its language', () => {
    const html = renderDiagnosisMarkdown('```sql\nSELECT 1;\n```');
    expect(html).toContain('diagnosis-code-wrap');
    expect(html).toContain('language-sql');
    expect(html).toContain('SELECT');
    expect(html).toContain('hljs-number">1</span>;');
    expect(html).toContain('data-code-copy="SELECT%201%3B"');
  });

  it('keeps Mermaid source as code while streaming and marks it for rendering when complete', () => {
    const source = '```mermaid\nflowchart LR\n  API --> DB\n```';
    expect(renderDiagnosisMarkdown(source)).toContain('diagnosis-code-wrap');
    const html = renderDiagnosisMarkdown(source, { renderMermaid: true });
    expect(html).toContain('diagnosis-mermaid');
    expect(html).toContain('data-mermaid-source=');
    expect(html).toContain('flowchart LR');
  });

  it('uses identical rendering for the same live and persisted source', () => {
    const source = '## 结论\n\n**关键证据**\n\n```sql\nSELECT 1;\n```';
    expect(renderDiagnosisMarkdown(source)).toBe(
      renderDiagnosisMarkdown(source)
    );
  });
});
