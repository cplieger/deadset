// Only a file of the configuration the run drops uses label.
export function label(at: number): string {
  return `#${String(at)}`;
}
// Nothing uses plain.
export function plain(at: number): string {
  return String(at);
}
