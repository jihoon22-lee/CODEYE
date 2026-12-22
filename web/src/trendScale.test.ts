import { describe, expect, it } from 'vitest';
import { trendScale } from './trendScale';

// TC-1832: one value many times larger than the rest is shortened, so the other runs keep heights
// that can be told apart; without such a value every height stays in proportion.
describe('the height of the trend values', () => {
  const usual = [11, 6, 10, 14, 9, 13, 8, 12, 7];

  it('draws every value in proportion when none stands far out', () => {
    const s = trendScale([...usual, 40]);
    expect(s.cut).toBeNull();
    expect(s.max).toBe(40);
    expect(s.share(40)).toBe(1);
    expect(s.share(10)).toBe(0.25);
    expect(s.share(0)).toBe(0);
  });

  it('shortens the one very large value and keeps the others readable and in order', () => {
    const s = trendScale([...usual, 412, 0]);
    expect(s.cut).toBe(14);
    expect(s.max).toBe(412);
    expect(s.share(412)).toBe(1);
    // The largest of the others takes most of the height, the rest in proportion to it.
    expect(s.share(14)).toBeGreaterThan(0.6);
    expect(s.share(7)).toBeCloseTo(s.share(14) / 2);
    expect(s.share(0)).toBe(0);
    expect(s.at).toBeGreaterThan(s.share(14));
    expect(s.at).toBeLessThan(s.share(412));
  });

  it('keeps the order among several very large values, above the break', () => {
    const s = trendScale([...usual, 90, 412]);
    expect(s.cut).toBe(14);
    expect(s.share(90)).toBeGreaterThan(s.at);
    expect(s.share(90)).toBeLessThan(s.share(412));
  });

  it('does not call values large when they are common or there is little to compare with', () => {
    // Three of eight are large: that is the usual size here, not an exception.
    expect(trendScale([5, 6, 7, 8, 6, 300, 310, 320]).cut).toBeNull();
    expect(trendScale([1, 1, 300]).cut).toBeNull();
    // Runs with nothing counted say nothing about the usual size.
    expect(trendScale([0, 0, 0, 0, 0, 2, 50]).cut).toBeNull();
    expect(trendScale([]).share(0)).toBe(0);
    expect(trendScale([0, 0]).share(0)).toBe(0);
  });
});
