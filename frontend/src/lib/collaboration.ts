export const collaborationOptions = [
  '严格串行',
  '谨慎协同',
  '适度协同',
  '积极协同',
  '并行优先'
].map((label, index) => ({
  label,
  value: index + 1,
  icon: `signal:${index + 1}`
}));
export function collaborationOption(level: number = 2) {
  return collaborationOptions[level - 1] ?? collaborationOptions[1];
}
