import styles from './features.module.css';

const CONTRIBUTORS = [
  { handle: 'maya-chen', score: 84, pct: 100, lead: true },
  { handle: 'dev-kapoor', score: 61, pct: 73, lead: false },
  { handle: 'liam-ng', score: 58, pct: 69, lead: false },
  { handle: 'sara-k', score: 49, pct: 58, lead: false },
] as const;

// 5x14 activity intensity matrix (0..4) representing 70 UTC days for a live repo heatmap
const HEATMAP = [
  1, 2, 0, 3, 4, 2, 1, 0, 2, 3, 4, 3, 2, 4, 2, 3, 1, 2, 3, 4, 2, 1, 3, 4, 2, 3, 4, 3, 0, 1, 2, 4, 3,
  2, 1, 2, 3, 2, 4, 3, 2, 4, 1, 2, 3, 2, 4, 3, 0, 1, 2, 4, 3, 4, 3, 2, 2, 1, 3, 4, 2, 1, 2, 3, 4, 2,
  3, 4, 4, 3,
] as const;

const TEAM_WEEKS = [
  { week: 'W1', platform: 62, frontend: 48, scoring: 38 },
  { week: 'W2', platform: 74, frontend: 58, scoring: 44 },
  { week: 'W3', platform: 86, frontend: 64, scoring: 54 },
  { week: 'W4', platform: 96, frontend: 72, scoring: 66 },
] as const;

const RULES = [
  { name: 'Review approved', weight: '4×', fill: 80, active: true },
  { name: 'Pull request merged', weight: '5×', fill: 94, active: true },
  { name: 'Issue triaged', weight: '2×', fill: 42, active: false },
  { name: 'Commit pushed', weight: '1×', fill: 22, active: false },
] as const;

export function ContributorsVisual() {
  return (
    <div className={styles.barsWrap}>
      {CONTRIBUTORS.map(row => (
        <div key={row.handle} className={styles.barItem}>
          <div className={styles.barLabelRow}>
            <span className={styles.barHandle}>{row.handle}</span>
            <span className={styles.barScore}>{row.score}</span>
          </div>
          <div className={styles.barTrack}>
            <span
              data-lead={row.lead || undefined}
              className={styles.barFill}
              style={{ width: `${row.pct}%` }}
            />
          </div>
        </div>
      ))}
      <div className={styles.splitWrap}>
        <div className={styles.splitBar} aria-hidden="true">
          <span className={styles.splitCommits} />
          <span className={styles.splitPrs} />
          <span className={styles.splitReviews} />
        </div>
        <div className={styles.splitLegend}>
          <span>Commits 21%</span>
          <span>PRs 36%</span>
          <span className={styles.legendAccent}>Reviews 43%</span>
        </div>
      </div>
    </div>
  );
}

export function RepositoriesVisual() {
  return (
    <div className={styles.heatWrap}>
      <div className={styles.heatStats}>
        <div className={styles.heatStat}>
          <span className={styles.heatVal}>42</span>
          <span className={styles.heatSub}>Merged PRs</span>
        </div>
        <div className={styles.heatStat}>
          <span className={styles.heatValAccent}>94%</span>
          <span className={styles.heatSub}>Reviewed</span>
        </div>
        <div className={styles.heatStat}>
          <span className={styles.heatVal}>19</span>
          <span className={styles.heatSub}>Reviewers</span>
        </div>
      </div>
      <div className={styles.heatGrid} aria-hidden="true">
        {HEATMAP.map((level, idx) => (
          <span key={idx} data-level={level} className={styles.heatCell} />
        ))}
      </div>
    </div>
  );
}

export function TeamsVisual() {
  return (
    <div className={styles.colsWrap}>
      <div className={styles.colsChart}>
        {TEAM_WEEKS.map(w => (
          <div key={w.week} className={styles.weekGroup}>
            <div className={styles.weekBars}>
              <span className={styles.colPlatform} style={{ height: `${w.platform}%` }} />
              <span className={styles.colFrontend} style={{ height: `${w.frontend}%` }} />
              <span className={styles.colScoring} style={{ height: `${w.scoring}%` }} />
            </div>
            <span className={styles.weekLabel}>{w.week}</span>
          </div>
        ))}
      </div>
      <div className={styles.colsLegend}>
        <span>
          <i className={styles.swatchGold} /> Platform
        </span>
        <span>
          <i className={styles.swatchMid} /> Frontend
        </span>
        <span>
          <i className={styles.swatchLow} /> Scoring
        </span>
      </div>
    </div>
  );
}

export function RulesVisual() {
  return (
    <div className={styles.slidersWrap}>
      {RULES.map(rule => (
        <div key={rule.name} className={styles.sliderRow}>
          <div className={styles.sliderMeta}>
            <span className={styles.sliderName}>{rule.name}</span>
            <span data-active={rule.active || undefined} className={styles.sliderBadge}>
              {rule.weight}
            </span>
          </div>
          <div className={styles.sliderTrack} aria-hidden="true">
            <span
              data-active={rule.active || undefined}
              className={styles.sliderFill}
              style={{ width: `${rule.fill}%` }}
            />
            <span
              data-active={rule.active || undefined}
              className={styles.sliderThumb}
              style={{ left: `${rule.fill}%` }}
            />
          </div>
        </div>
      ))}
    </div>
  );
}
