import { expect, it } from 'vitest';
import pathRules from '../../internal/worker/review/record/priority.go?raw';
import { SECONDARY_NOT_FOR_GO, SECONDARY_SEGMENTS, secondaryPath, secondaryReviewPath } from './reportGroups';

// The screen classifies paths with a copy of the default secondary rule.
it('uses the secondary path rule of the report builder', () => {
  const rule = /var DefaultSecondary = SecondaryRule\{([^]*?)\n\}/.exec(pathRules)![1];
  const list = (name: string) => [...new RegExp(`${name}:\\s*\\[\\]string\\{([^}]*)\\}`).exec(rule)![1].matchAll(/"([^"]+)"/g)].map(m => m[1]);
  expect(SECONDARY_SEGMENTS).toEqual(list('Segments'));
  expect(SECONDARY_NOT_FOR_GO).toEqual(list('NotForGo'));
  expect(secondaryPath('fixtures/go/a.go')).toBe(true);
  expect(secondaryPath('internal/Tests/Data/x.py')).toBe(true);
  expect(secondaryPath('tests/x.py')).toBe(false);
  expect(secondaryPath('cmd/build/main.go')).toBe(false);
  expect(secondaryPath('web/build/app.js')).toBe(true);
  // The file name is not a directory.
  expect(secondaryPath('internal/examples')).toBe(false);
  expect(secondaryReviewPath('internal/examples/demo.go')).toBe(true);
  expect(secondaryReviewPath('cmd/build/main.go')).toBe(false);
  expect(secondaryReviewPath('cmd/run_test.go')).toBe(true);
  expect(secondaryReviewPath('service/test_worker.py')).toBe(true);
  expect(secondaryReviewPath('web/MyComponent.spec.tsx')).toBe(true);
  expect(secondaryReviewPath('service/tests/load.go')).toBe(true);
});
