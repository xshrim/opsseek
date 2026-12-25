import { api } from '../../src/lib/api';
import { mount } from 'svelte';
import SkillRegistryPage from '../../src/features/skill/SkillRegistryPage.svelte';

const scope = { id: 'platform', type: 'platform', name: '平台' };
const skills = [
  {
    id: 'builtin',
    scope_id: scope.id,
    name: '内置示例',
    description: '只读的标准技能',
    source: 'built-in',
    default_version_id: 'builtin-v1',
    tags: [],
    maintainer: 'system',
    status: 'active'
  },
  {
    id: 'custom',
    scope_id: scope.id,
    name: '自建示例',
    description: '可编辑的标准技能',
    source: 'imported',
    default_version_id: 'custom-v1',
    tags: [],
    maintainer: '',
    status: 'active'
  }
] as const;
api.skills = async () => ({
  items: skills.map((s) => ({ ...s, tags: [] })),
  total: skills.length,
  has_more: false,
  next: null
});
mount(SkillRegistryPage, {
  target: document.getElementById('fixture')!,
  props: {
    skills: skills.map((s) => ({ ...s, tags: [] })),
    scopeId: scope.id,
    scopeName: () => scope.name,
    manageScopes: location.search.includes('readonly') ? [] : [scope],
    onReload: async () => {},
    onNotice: (message: string) => {
      document.getElementById('notice')!.textContent = message;
    },
    onError: (message: string) => {
      document.getElementById('notice')!.textContent = message;
    }
  }
});
