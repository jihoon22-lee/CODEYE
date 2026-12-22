// How tall the trend chart draws its values. Heights are in proportion to the largest value, unless a
// few values are so much larger than the rest that the other runs would all lie on the axis: those
// few are then drawn shortened, above a break. The numbers written beside them are never changed.

// The values are shortened when they are at least FAR times the largest of the others.
const FAR = 5;
// The height the others get when something is shortened, where the break is drawn, and where the
// shortened values start.
const REST = 0.7, BREAK = 0.78, SHORTENED = 0.86;

export interface TrendScale {
  // The largest value.
  max: number;
  // The largest value drawn in proportion when larger ones are shortened; null: nothing is.
  cut: number | null;
  // Where the break is, as a share of the height.
  at: number;
  // The height of a value, as a share of the panel's height.
  share: (value: number) => number;
}

export function trendScale(values: number[]): TrendScale {
  // Runs with nothing counted say nothing about the usual size.
  const sorted = values.filter(v => v > 0).sort((a, b) => a - b);
  const max = sorted.at(-1) ?? 0;
  // At most a quarter of the values can be exceptions.
  for (let few = 1; few <= Math.floor(sorted.length / 4); few++) {
    const usual = sorted[sorted.length - few - 1]!;
    if (sorted[sorted.length - few]! < usual * FAR) continue;
    return { max, cut: usual, at: BREAK, share: v => (v <= usual ? (v / usual) * REST : SHORTENED + (1 - SHORTENED) * (v / max)) };
  }
  return { max, cut: null, at: 1, share: v => (max === 0 ? 0 : v / max) };
}
