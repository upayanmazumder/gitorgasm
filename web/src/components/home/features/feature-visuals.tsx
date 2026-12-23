import { SAMPLE_CONTRIBUTORS } from '../sample-scores';
import styles from './features.module.css';
import { RulesTuner } from './rules-tuner';

// 10 weeks x 7 days (Mon-Sun) UTC activity intensity levels (0..4) for an authentic calendar heatmap
const HEATMAP_WEEKS = [
  [1, 2, 0, 2, 3, 1, 0],
  [2, 3, 2, 1, 2, 0, 1],
  [1, 2, 3, 2, 4, 1, 0],
  [2, 1, 2, 3, 2, 1, 0],
  [0, 2, 3, 4, 2, 1, 1],
  [2, 3, 2, 3, 3, 2, 0],
  [3, 4, 3, 2, 4, 1, 1],
  [2, 3, 4, 4, 3, 2, 1],
  [3, 4, 3, 4, 4, 2, 1],
  [4, 4, 3, 4, 3, 2, 2],
] as const;

const DAY_LABELS = ['Mon', '', 'Wed', '', 'Fri', '', ''] as const;

const TEAMS = [
  { name: 'Platform', members: '7 contributors · 94 reviews', score: 428, pct: 100, lead: true },
  { name: 'Frontend', members: '5 contributors · 63 reviews', score: 316, pct: 74, lead: false },
  {
    name: 'Data & Scoring',
    members: '4 contributors · 48 reviews',
    score: 274,
    pct: 64,
    lead: false,
  },
] as const;

export function ContributorsSpread() {
  return (
    <div className={styles.spreadBars}>
      {SAMPLE_CONTRIBUTORS.map(row => (
        <div key={row.handle} className={styles.spreadBarRow}>
          <div className={styles.spreadBarMeta}>
            <div>
              <span className={styles.spreadHandle}>{row.handle}</span>
              <span className={styles.spreadSub}>
                {row.commits} commits · {row.mergedPrs} PRs · {row.reviews} reviews
              </span>
            </div>
            <span data-lead={row.lead || undefined} className={styles.spreadScore}>
              {row.score}
            </span>
          </div>
          <div className={styles.spreadTrack}>
            <span
              data-lead={row.lead || undefined}
              className={styles.spreadFill}
              style={{ width: `${row.pct}%` }}
            />
          </div>
        </div>
      ))}
    </div>
  );
}

export function RepositoriesSpread() {
  return (
    <figure className={styles.heatFigure}>
      <div className={styles.heatTopMeta}>
        <span className={styles.heatRepo}>gitorgasm/core</span>
        <span className={styles.heatRange}>
          Oct 15 – Dec 23 UTC · 42 merged PRs · 19 active reviewers
        </span>
      </div>
      <div className={styles.heatCalendar} aria-hidden="true">
        <div className={styles.heatDayAxis}>
          {DAY_LABELS.map((label, idx) => (
            <span key={idx}>{label}</span>
          ))}
        </div>
        <div className={styles.heatWeeks}>
          {HEATMAP_WEEKS.map((week, wIdx) => (
            <div key={wIdx} className={styles.heatWeekCol}>
              {week.map((level, dIdx) => (
                <span key={dIdx} data-level={level} className={styles.heatCell} />
              ))}
            </div>
          ))}
        </div>
      </div>
      <div className={styles.heatDateAxis} aria-hidden="true">
        <span>Oct 15</span>
        <span>Nov 18</span>
        <span>Dec 23</span>
      </div>
      <figcaption className={styles.heatLegend}>
        <span>
          10-week UTC daily activity calendar — activity climbs steadily in the final 3 weeks.
        </span>
        <span className={styles.heatScale} aria-hidden="true">
          Less
          <i data-level="0" />
          <i data-level="1" />
          <i data-level="2" />
          <i data-level="3" />
          <i data-level="4" />
          More
        </span>
      </figcaption>
    </figure>
  );
}

export function TeamsSpread() {
  return (
    <div className={styles.teamColumns}>
      {TEAMS.map(team => (
        <div key={team.name} className={styles.teamCol}>
          <div className={styles.teamColHeader}>
            <span className={styles.teamColName}>{team.name}</span>
            <span className={styles.teamColMeta}>{team.members}</span>
          </div>
          <div className={styles.teamBarStage}>
            <div
              data-lead={team.lead || undefined}
              className={styles.teamBarBlock}
              style={{ width: `${team.pct}%` }}
            >
              <span className={styles.teamBarValue}>{team.score}</span>
            </div>
          </div>
        </div>
      ))}
    </div>
  );
}

export function RulesSpread() {
  return <RulesTuner />;
}
