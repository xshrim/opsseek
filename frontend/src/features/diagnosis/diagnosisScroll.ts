type Conversation = {
  session?: string;
  question?: string;
  generating: boolean;
};

// Position a new turn once. As the answer grows, it consumes the reserved
// space below the question before the viewport starts following the answer.
export function followDiagnosisQuestion(
  list: HTMLElement,
  initial: Conversation
) {
  let previous: Conversation | undefined;
  let following = false;
  let anchor: HTMLElement | null = null;
  let frame = 0;
  let tail: Element | null = null;

  function position() {
    if (!anchor || !list.contains(anchor) || !list.clientHeight) return;
    const last = list.lastElementChild;
    if (!last || last !== tail) return;
    const height = list.clientHeight;
    const offset = height / 3;
    const question = anchor.getBoundingClientRect();
    const top =
      question.top - list.getBoundingClientRect().top + list.scrollTop;
    const extra = parseFloat(list.style.paddingTop || '0');
    if (extra || top < offset) {
      const normal = extra || parseFloat(getComputedStyle(list).paddingTop);
      const padding = normal + offset - top;
      if (Math.abs(normal - padding) > 0.5)
        list.style.paddingTop = Math.max(0, padding) + 'px';
    }
    const remaining =
      height - offset - (last.getBoundingClientRect().bottom - question.top);
    list.style.paddingBottom = Math.max(0, Math.ceil(remaining)) + 'px';
    if (following) list.scrollTop = list.scrollHeight - height;
  }

  function onScroll() {
    if (!anchor || frame) return;
    following = list.scrollHeight - list.clientHeight - list.scrollTop <= 8;
  }

  const observer =
    typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(position);
  function update(turn: Conversation) {
    const changed = turn.session !== previous?.session;
    const newQuestion = turn.question !== previous?.question;
    const start = turn.question && (changed ? turn.generating : newQuestion);
    previous = turn;
    if (changed || newQuestion) {
      cancelAnimationFrame(frame);
      frame = 0;
      observer?.disconnect();
      tail = null;
      anchor = null;
      list.style.removeProperty('padding-top');
      list.style.removeProperty('padding-bottom');
      following = Boolean(start);
    }
    if (!turn.question || (!start && !anchor && !frame)) return;
    if (
      anchor &&
      list.contains(anchor) &&
      list.lastElementChild === tail &&
      observer
    )
      return;
    cancelAnimationFrame(frame);
    frame = requestAnimationFrame(() => {
      frame = 0;
      const target = Array.from(
        list.querySelectorAll<HTMLElement>('.diagnosis-message-f.user')
      ).find((item) => item.dataset.diagnosisMessageId === turn.question);
      if (!target) return;
      anchor = target;
      tail = list.lastElementChild;
      observer?.disconnect();
      observer?.observe(list);
      observer?.observe(target);
      if (tail) observer?.observe(tail);
      position();
    });
  }
  list.addEventListener('scroll', onScroll, { passive: true });
  update(initial);
  return {
    update,
    destroy() {
      cancelAnimationFrame(frame);
      observer?.disconnect();
      list.removeEventListener('scroll', onScroll);
    }
  };
}
