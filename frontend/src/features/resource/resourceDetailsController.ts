import type { ApplicationReference, Relation, TopologyNode } from '../../lib/api';

type ResourceDetails = { relations: Relation[]; topology: TopologyNode[] };
type Options = {
  selectedId: () => string;
  relations: (id: string, signal: AbortSignal) => Promise<ResourceDetails>;
  applications: (id: string, signal: AbortSignal) => Promise<ApplicationReference[]>;
  onRelations: (details: ResourceDetails) => void;
  onApplications: (id: string, applications: ApplicationReference[]) => void;
  onError: (error: unknown, message: string) => void;
};

export function createResourceDetailsController(options: Options) {
  let controller: AbortController | null = null;
  function cancel() {
    controller?.abort();
    controller = null;
  }
  async function load(id: string) {
    cancel();
    const current = new AbortController();
    controller = current;
    const active = () => !current.signal.aborted && options.selectedId() === id;
    const results = await Promise.allSettled([
      options.relations(id, current.signal),
      options.applications(id, current.signal)
    ]);
    if (!active()) return;
    const [relations, applications] = results;
    if (relations.status === 'fulfilled') options.onRelations(relations.value);
    else options.onError(relations.reason, '资源关系加载失败');
    if (applications.status === 'fulfilled') options.onApplications(id, applications.value);
    else options.onError(applications.reason, '资源应用引用加载失败');
    if (controller === current) controller = null;
  }
  return { load, cancel };
}
