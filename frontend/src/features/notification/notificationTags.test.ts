import { expect, it } from 'vitest';
import { parseNotificationTags, targetDraft } from './notificationTags';

it('round trips tag templates without splitting Go assignments, quoted colons or URLs', () => {
  const tags = {
    '{{ $env := .labels.env }}{{ $env }}': '{{printf "%s:%s" .task .level}}',
    '{{if eq .task "a:b"}}yes{{else}}no{{end}}': 'https://example.test:8080'
  };
  const draft = targetDraft({
    tags,
    recipients: [],
    enabled: true,
    channel_id: 'test',
    subject_template: 'title',
    body_template: 'body',
    body_format: 'plain'
  });
  expect(parseNotificationTags(draft.tagsText)).toEqual({ tags, error: '' });
  expect(parseNotificationTags(' 环境 ： 生产 \n\n').tags).toEqual({
    环境: '生产'
  });
  expect(parseNotificationTags('').tags).toEqual({});
});

it('rejects missing or duplicate keys and empty values', () => {
  for (const line of ['env', ':prod', 'key: ', 'env:prod\n env: staging']) {
    expect(parseNotificationTags(line).error).toBeTruthy();
  }
});
