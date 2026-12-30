let strings: Record<string, string> = {};
export function installLanguage(data: unknown) {
  const pack = data as {version?: number, locale?: string, strings?: Record<string, string>} | null;
  strings = pack?.version === 1 && pack.locale === 'en' && pack.strings &&
    Object.values(pack.strings).every(value => typeof value === 'string' && value.length > 0)
    ? pack.strings : {};
  if (typeof document !== 'undefined') document.documentElement.lang = Object.keys(strings).length ? 'en' : 'ru';
}
export function tr(key: string) {
  return Object.hasOwn(strings, key) ? strings[key] : key;
}
export function locale() {
  return Object.keys(strings).length ? 'en-GB' : 'ru-RU';
}
