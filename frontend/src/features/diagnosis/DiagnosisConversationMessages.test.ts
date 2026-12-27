import { createClassComponent } from 'svelte/legacy';
import {
  appendDiagnosisEvent,
  reduceDiagnosisStreamEvent,
  restoreDiagnosisStream
} from './diagnosisSession';
import DiagnosisGuidanceQueue from './DiagnosisGuidanceQueue.svelte';
import { expect, it, vi } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import type { DiagnosisSnapshot } from '../../lib/api';
import DiagnosisConversationMessages from './DiagnosisConversationMessages.svelte';
import { diagnosisActionLabel, diagnosisStatusLabel } from './diagnosisUtils';
import { diagnosisMessageClipboardText } from './diagnosisPresentation';

const content = '检查数据库。\n\n再查缓存。\n\n缓存超时。';

it.each(['generating', 'completed', 'history', 'interrupted', 'timeout'])(
  'keeps explanations beside their tools when %s',
  async (stage) => {
    const timeout = stage === 'timeout';
    const history = stage === 'history' || stage === 'interrupted' || timeout;
    const collapsed = stage === 'history' || stage === 'completed';
    const events: NonNullable<DiagnosisSnapshot['events']> = [];
    const snapshot: DiagnosisSnapshot = {
      session: {
        id: 's',
        scope_id: 'scope',
        title: '测试',
        status: collapsed ? 'succeeded' : 'analyzing',
        error_code: '',
        error_message: '',
        started_at: '',
        created_at: '',
        updated_at: ''
      },
      targets: [],
      evidence: [],
      causal_chains: [],
      runs: [
        {
          id: 'run',
          session_id: 's',
          sequence: 1,
          attempt: 1,
          status: timeout ? 'failed' : history ? 'succeeded' : 'running',
          answer_message_id: history ? 'a' : undefined
        }
      ],
      messages: history
        ? [
            {
              id: 'a',
              session_id: 's',
              created_at: new Date().toISOString(),
              role: 'assistant',
              content: timeout ? '检查数据库。\n\n再查缓存。' : content,
              partial: stage === 'interrupted' || timeout
            }
          ]
        : [],
      events
    };
    function emit(type: string, payload: Record<string, unknown>) {
      events.push({
        id: events.length + 1,
        session_id: 's',
        created_at: new Date().toISOString(),
        type,
        payload: { run_id: 'run', attempt: 1, ...payload }
      });
    }
    emit('execution.started', {});
    for (const [iteration, text, tool] of [
      [1, '检查数据库。', 'db_read'],
      [2, '再查缓存。', 'cache_read']
    ] as const) {
      emit('assistant.delta', { iteration, text: text.slice(0, 2) });
      emit('assistant.delta', { iteration, text: text.slice(2) });
      emit('assistant.progress', { iteration, text, in_answer: true });
      emit('tool.completed', {
        iteration,
        tool,
        resource_id: tool,
        call_id: tool
      });
      emit('model.resumed', { iteration });
    }
    if (timeout) {
      emit('assistant.partial', { text: snapshot.messages[0].content });
      emit('diagnosis.failed', { message: 'provider response idle timeout' });
      snapshot.messages.push({
        id: 'q2',
        session_id: 's',
        role: 'user',
        created_at: new Date().toISOString(),
        content: '继续'
      });
    } else emit('assistant.delta', { iteration: 3, text: '缓存超时。' });
    if (collapsed) emit('assistant.completed', { text: content });
    const target = document.createElement('div');
    const component = mount(DiagnosisConversationMessages, {
      target,
      props: {
        diagnosisSnapshot: snapshot,
        diagnosisGenerating: stage === 'generating',
        diagnosisAnswerCompleted: stage === 'completed',
        diagnosisStreamingText: history ? '' : content,
        diagnosisHasPersistedNewAnswer: () => history,
        diagnosisHasRunningActions: () => false,
        diagnosisActionLabel,
        diagnosisStatusLabel,
        formatDate: () => '',
        renderMarkdown: (text) => text,
        isLastDiagnosisUser: () => false,
        beginDiagnosisEdit: vi.fn(),
        saveDiagnosisEdit: vi.fn(),
        copyDiagnosisMessage: vi.fn(),
        copyStreamingAnswer: vi.fn(),
        copyDiagnosisAction: vi.fn(),
        loadOlder: vi.fn()
      }
    });
    try {
      flushSync();
      const details = target.querySelector('details');
      expect(Boolean(details)).toBe(collapsed);
      expect(
        target.querySelector('.diagnosis-bubble-f')?.textContent?.trim()
      ).toBe(timeout ? '' : '缓存超时。');
      if (timeout)
        expect(
          target.querySelector('.diagnosis-interruption')?.textContent
        ).toContain('模型响应超时，未生成最终回答');
      if (collapsed) {
        expect(details?.open).toBe(false);
        target.querySelector('summary')?.click();
        expect(details?.open).toBe(true);
      }
      const text = target.querySelector(
        '.diagnosis-live-timeline'
      )?.textContent;
      expect(text).toMatch(/检查数据库。.*db_read.*再查缓存。.*cache_read/s);
      expect(text).not.toContain('缓存超时。');
      if (stage === 'history') {
        expect(
          diagnosisMessageClipboardText(snapshot.messages[0], false, snapshot)
        ).toBe('缓存超时。');
        expect(
          diagnosisMessageClipboardText(snapshot.messages[0], true, snapshot)
        ).toMatch(/检查数据库。.*db_read.*再查缓存。.*cache_read.*缓存超时。/s);
      }
    } finally {
      await unmount(component);
    }
  }
);

it('shows each action immediately, even after a queued follow-up, and collapses only on completion', () => {
  let snapshot: DiagnosisSnapshot = {
    session: {
      id: 's',
      scope_id: 'scope',
      title: '测试',
      status: 'collecting',
      error_code: '',
      error_message: '',
      started_at: '',
      created_at: '',
      updated_at: ''
    },
    messages: [],
    targets: [],
    evidence: [],
    causal_chains: [],
    runs: [
      { id: 'run', sequence: 1, attempt: 1, session_id: 's', status: 'running' }
    ]
  };
  let state = restoreDiagnosisStream(snapshot);
  const target = document.createElement('div');
  const component = createClassComponent({
    component: DiagnosisConversationMessages,
    target,
    props: {
      diagnosisSnapshot: snapshot,
      diagnosisGenerating: true,
      diagnosisHasPersistedNewAnswer: () => false,
      diagnosisHasRunningActions: () => false,
      diagnosisActionLabel,
      diagnosisStatusLabel,
      formatDate: () => '',
      renderMarkdown: (text: string) => text,
      isLastDiagnosisUser: () => false,
      beginDiagnosisEdit: vi.fn(),
      saveDiagnosisEdit: vi.fn(),
      copyDiagnosisMessage: vi.fn(),
      copyStreamingAnswer: vi.fn(),
      copyDiagnosisAction: vi.fn(),
      loadOlder: vi.fn()
    }
  });
  let cursor = 0;
  function emit(type: string, data: Record<string, unknown> = {}) {
    const payload = { run_id: 'run', attempt: 1, ...data };
    snapshot = appendDiagnosisEvent(snapshot, type, payload, ++cursor)!;
    if (payload.run_id === 'run')
      state = reduceDiagnosisStreamEvent(state, type, payload).state;
    component.$set({
      diagnosisSnapshot: snapshot,
      diagnosisGenerating: state.generating,
      diagnosisStreamingText: state.text,
      diagnosisAnswerCompleted: state.answerCompleted
    });
    flushSync();
  }
  const action = { tool: 'read_observation', iteration: 1, call_id: 'call1' };
  const knowledge = { tool: 'search', iteration: 2, call_id: 'k' };
  try {
    emit('execution.started');
    emit('message.created', { run_id: 'next' });
    emit('assistant.delta', { iteration: 1, text: '查记录。' });
    expect(target.textContent).toContain('查记录。');
    emit('assistant.progress', {
      iteration: 1,
      text: '查记录。',
      in_answer: true
    });
    emit('tool.requested', { ...action, purpose: '核对重启前的内存峰值' });
    expect(target.textContent).toMatch(/查记录。.*read_observation.*等待执行/s);
    emit('tool.started', action);
    expect(target.textContent).toContain('执行中');
    emit('tool.completed', action);
    expect(target.textContent).toContain(
      'read_observation · 核对重启前的内存峰值'
    );
    expect(target.textContent).toContain('已完成');
    emit('model.resumed', { iteration: 1 });
    emit('assistant.delta', { iteration: 2, text: '再查知识库。' });
    emit('knowledge.requested', {
      ...knowledge,
      purpose: '查找同类故障的处理记录'
    });
    expect(target.textContent).toContain('查找同类故障的处理记录');
    expect(target.textContent).toMatch(
      /read_observation.*再查知识库。.*检索知识/s
    );
    emit('investigation.updated', {
      task_ref: 'task',
      objective: '分析日志',
      status: 'running'
    });
    emit('investigation.progress', {
      task_ref: 'task',
      event_type: 'knowledge.completed',
      detail: knowledge
    });
    emit('knowledge.completed', knowledge);
    emit('investigation.updated', {
      task_ref: 'task',
      objective: '分析日志',
      status: 'succeeded'
    });
    expect(target.querySelectorAll('.diagnosis-live-action')).toHaveLength(3);
    emit('model.resumed', { iteration: 2 });
    emit('assistant.delta', { iteration: 3, text: '最终' });
    expect(target.querySelector('details')).toBeNull();
    expect(target.textContent).toMatch(
      /查记录。.*read_observation.*再查知识库。.*检索知识.*分析日志.*最终/s
    );
    emit('assistant.delta', { iteration: 3, text: '回答' });
    emit('assistant.completed', {
      iteration: 3,
      text: '查记录。\n\n再查知识库。\n\n最终回答'
    });
    expect(target.querySelector('details')?.open).toBe(false);
    expect(
      target.querySelector('.diagnosis-bubble-f')?.textContent?.trim()
    ).toBe('最终回答');
    target.querySelector('summary')?.click();
    expect(target.querySelector('details')?.open).toBe(true);
    expect(target.querySelector('details')?.textContent).not.toContain(
      '最终回答'
    );
  } finally {
    component.$destroy();
  }
});

it('only shows individual guidance controls', async () => {
  const target = document.createElement('div');
  const component = mount(DiagnosisGuidanceQueue, {
    target,
    props: {
      messages: [
        {
          id: 'q',
          session_id: 's',
          role: 'user',
          content: '继续执行这条诊断消息',
          created_at: ''
        }
      ],
      onEdit: vi.fn(),
      onDelete: vi.fn(),
      onGuide: vi.fn()
    }
  });
  try {
    flushSync();
    expect(target.textContent?.trim()).toBe('继续执行这条诊断消息');
    expect(
      target
        .querySelector<HTMLElement>('.diagnosis-guidance-content')
        ?.getAttribute('data-tooltip')
    ).toBe('继续执行这条诊断消息');
    expect(
      [...target.querySelectorAll('button')].map((b) =>
        b.getAttribute('aria-label')
      )
    ).toEqual([
      '拖动以调整队列顺序',
      '立即引导',
      '编辑引导消息',
      '删除引导消息'
    ]);
  } finally {
    await unmount(component);
  }
});

it('reorders guidance messages by dragging the handle', async () => {
  const target = document.createElement('div');
  const onReorder = vi.fn();
  const component = mount(DiagnosisGuidanceQueue, {
    target,
    props: {
      messages: [
        {
          id: 'first',
          session_id: 's',
          role: 'user',
          content: '第一条',
          created_at: ''
        },
        {
          id: 'second',
          session_id: 's',
          role: 'user',
          content: '第二条',
          created_at: ''
        }
      ],
      onEdit: vi.fn(),
      onDelete: vi.fn(),
      onGuide: vi.fn(),
      onReorder
    }
  });
  try {
    flushSync();
    const handles = target.querySelectorAll<HTMLButtonElement>(
      '.diagnosis-guidance-drag-handle'
    );
    const transfer = {
      effectAllowed: '',
      setData: vi.fn()
    } as unknown as DataTransfer;
    const start = new Event('dragstart', { bubbles: true }) as DragEvent;
    Object.defineProperty(start, 'dataTransfer', { value: transfer });
    handles[0].dispatchEvent(start);
    const drop = new Event('drop', {
      bubbles: true,
      cancelable: true
    }) as DragEvent;
    Object.defineProperty(drop, 'clientY', { value: 1 });
    target
      .querySelectorAll<HTMLElement>('.diagnosis-guidance-item')[1]
      .dispatchEvent(drop);
    expect(onReorder).toHaveBeenCalledExactlyOnceWith(['second', 'first']);
  } finally {
    await unmount(component);
  }
});
