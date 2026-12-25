/** Joins days in a row that have the same people, so a schedule shows one bar for them instead of one box a day. */
export type RunPlace = {
  /** The day starts, ends or sits inside a bar. A bar of one day does both. */
  starts: boolean;
  ends: boolean;
  /** Days in the bar. */
  length: number;
};

/** One text for each day, or an empty text where nothing is planned. An empty day is never joined. */
export function runPlaces(keys: string[]): RunPlace[] {
  const places: RunPlace[] = [];
  let from = 0;
  while (from < keys.length) {
    let to = from;
    while (keys[from] && to + 1 < keys.length && keys[to + 1] === keys[from]) to += 1;
    for (let index = from; index <= to; index += 1) places.push({ starts: index === from, ends: index === to, length: to - from + 1 });
    from = to + 1;
  }
  return places;
}

/** The first two letters that stand for a person, such as "DO" for dev.one. */
export function initials(name: string | undefined): string {
  const words = (name || '').split(/[\s._-]+/).filter(Boolean);
  if (!words.length) return '?';
  return (words.length > 1 ? words[0][0] + words[words.length - 1][0] : words[0].slice(0, 2)).toUpperCase();
}
