import { describe, expect, it } from 'vitest';
import type { DiagnosisSnapshot } from '../../lib/api';
import {
  diagnosisCitationSources,
  shouldShowEmptyDiagnosisAnswer
} from './diagnosisPresentation';

const snapshot = {
  messages: [
    { id: 'old', role: 'assistant', content: 'old answer' },
    { id: 'new', role: 'assistant', content: 'new answer' }
  ]
} as DiagnosisSnapshot;

describe('diagnosis answer presentation', () => {
  it('marks knowledge evidence and preserves its document source', () => {
    const citations = diagnosisCitationSources({
      ...snapshot,
      evidence: [
        {
          id: 'evidence-1',
          summary: {},
          content: {
            value: {
              chunk: {
                knowledge_base_id: 'kb-1',
                title: '连接池运行手册',
                source_uri: 'https://docs.example/runbook'
              }
            }
          }
        }
      ]
    } as DiagnosisSnapshot);

    expect(citations['evidence-1']).toEqual({
      title: '连接池运行手册',
      href: 'https://docs.example/runbook',
      kind: 'knowledge'
    });
  });

  it('waits for a durable succeeded snapshot before showing an empty answer', () => {
    expect(
      shouldShowEmptyDiagnosisAnswer(
        { ...snapshot, session: { ...snapshot.session, status: 'analyzing' } },
        true,
        '',
        false
      )
    ).toBe(false);
    expect(
      shouldShowEmptyDiagnosisAnswer(
        {
          ...snapshot,
          messages: [],
          session: { ...snapshot.session, status: 'succeeded' }
        },
        true,
        '',
        false
      )
    ).toBe(true);
    expect(
      shouldShowEmptyDiagnosisAnswer(
        { ...snapshot, session: { ...snapshot.session, status: 'succeeded' } },
        true,
        '',
        false
      )
    ).toBe(false);
  });
});
