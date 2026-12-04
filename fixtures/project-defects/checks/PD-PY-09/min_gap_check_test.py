# Copyright 2025, 2026 Andrew Medworth
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

"""Test cases for fixtures model constraints."""

import unittest
from datetime import date

import fmodel


class TestMinGapDaysCheck(unittest.TestCase):
    """The two tests the fix commit added to model_test.py."""

    def test_reverse_fixture_exactly_min_gap_days_apart_is_allowed(self):
        """Regression test: a gap of exactly min_gap_days satisfies a *minimum*
        gap of min_gap_days, so two fixed fixtures for the same pair of teams
        that many days apart must be schedulable, not rejected as too close."""
        a1 = fmodel.Team(division=1, club="A", index=1)
        a2 = fmodel.Team(division=1, club="A", index=2)
        fixed = [
            fmodel.ScheduledFixture(
                fixture=fmodel.Fixture(home_team=a1, away_team=a2),
                date=date(2025, 1, 1),
            ),
            fmodel.ScheduledFixture(
                fixture=fmodel.Fixture(home_team=a2, away_team=a1),
                date=date(2025, 1, 8),
            ),
        ]
        params = fmodel.Parameters(
            teams=[a1, a2],
            home_dates={"A": [date(2025, 1, 1), date(2025, 1, 8)]},
            unavailable_away_dates={"A": []},
            max_concurrent_home_matches={
                "A": fmodel.MaxConcurrentHomeMatches(default=None)
            },
            min_gap_days=7,
            fixed_fixtures=fixed,
        )
        fixtures = list(fmodel.solve(params))
        self.assertCountEqual(fixtures, fixed)

    def test_reverse_fixture_one_day_inside_min_gap_days_is_rejected(self):
        """A gap one day short of min_gap_days must still be rejected."""
        a1 = fmodel.Team(division=1, club="A", index=1)
        a2 = fmodel.Team(division=1, club="A", index=2)
        fixed = [
            fmodel.ScheduledFixture(
                fixture=fmodel.Fixture(home_team=a1, away_team=a2),
                date=date(2025, 1, 1),
            ),
            fmodel.ScheduledFixture(
                fixture=fmodel.Fixture(home_team=a2, away_team=a1),
                date=date(2025, 1, 7),
            ),
        ]
        params = fmodel.Parameters(
            teams=[a1, a2],
            home_dates={"A": [date(2025, 1, 1), date(2025, 1, 7)]},
            unavailable_away_dates={"A": []},
            max_concurrent_home_matches={
                "A": fmodel.MaxConcurrentHomeMatches(default=None)
            },
            min_gap_days=7,
            fixed_fixtures=fixed,
        )
        with self.assertRaises(ValueError):
            fmodel.solve(params)
