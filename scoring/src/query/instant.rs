use std::cmp::Ordering;
use std::fmt;
use std::str::FromStr;

use serde::{Deserialize, Deserializer, Serialize, Serializer, de};
use time::{Date, Duration, Month, OffsetDateTime, Time, UtcOffset};

use crate::ScoringError;

/// A UTC query boundary, including an explicitly supplied leap second.
///
/// Parse a timestamp with `str::parse`, or convert an ordinary `time::OffsetDateTime`
/// with `PeriodInstant::try_from`, which rejects unsupported years. Calendar operations are delegated to `time`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct PeriodInstant {
    instant: OffsetDateTime,
    leap_second: bool,
}

impl PeriodInstant {
    pub(super) fn date(self) -> Date {
        self.instant.date()
    }

    pub(super) fn checked_sub_days(self, days: i64) -> Option<Self> {
        // Subtracting a duration from an explicit leap second counts that extra second.
        let duration = Duration::days(days) - Duration::seconds(i64::from(self.leap_second));
        let instant = self.instant.checked_sub(duration)?;
        Self::try_from(instant).ok()
    }

    fn supported(instant: OffsetDateTime) -> bool {
        (-262_143..=262_142).contains(&instant.year())
    }

    pub(super) fn key(self) -> (i64, bool, u32) {
        (
            self.instant.unix_timestamp(),
            self.leap_second,
            self.instant.nanosecond(),
        )
    }
}

impl TryFrom<OffsetDateTime> for PeriodInstant {
    type Error = ScoringError;

    fn try_from(instant: OffsetDateTime) -> Result<Self, Self::Error> {
        let instant = instant
            .checked_to_offset(UtcOffset::UTC)
            .ok_or(ScoringError::InvalidPeriod)?;
        if !Self::supported(instant) {
            return Err(ScoringError::InvalidPeriod);
        }
        Ok(Self {
            instant,
            leap_second: false,
        })
    }
}

impl Ord for PeriodInstant {
    fn cmp(&self, other: &Self) -> Ordering {
        self.key().cmp(&other.key())
    }
}

impl PartialOrd for PeriodInstant {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        Some(self.cmp(other))
    }
}

impl FromStr for PeriodInstant {
    type Err = ScoringError;

    fn from_str(input: &str) -> Result<Self, Self::Err> {
        parse(input).ok_or(ScoringError::InvalidPeriod)
    }
}

impl fmt::Display for PeriodInstant {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        let (year, month, day) = self.instant.to_calendar_date();
        if year < 0 {
            write!(f, "-{:04}", year.unsigned_abs())?;
        } else if year > 9999 {
            write!(f, "+{year}")?;
        } else {
            write!(f, "{year:04}")?;
        }
        let (hour, minute, second) = self.instant.to_hms();
        let second = second + u8::from(self.leap_second);
        write!(f, "-{:02}-{day:02}T{hour:02}:{minute:02}:{second:02}", u8::from(month))?;
        let nanos = self.instant.nanosecond();
        if nanos != 0 {
            if nanos.is_multiple_of(1_000_000) {
                write!(f, ".{:03}", nanos / 1_000_000)?;
            } else if nanos.is_multiple_of(1_000) {
                write!(f, ".{:06}", nanos / 1_000)?;
            } else {
                write!(f, ".{nanos:09}")?;
            }
        }
        f.write_str("Z")
    }
}

impl Serialize for PeriodInstant {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        serializer.collect_str(self)
    }
}

impl<'de> Deserialize<'de> for PeriodInstant {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        struct Visitor;
        impl de::Visitor<'_> for Visitor {
            type Value = PeriodInstant;

            fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
                formatter.write_str("an RFC 3339 date and time string")
            }

            fn visit_str<E: de::Error>(self, value: &str) -> Result<Self::Value, E> {
                value.parse().map_err(E::custom)
            }
        }
        deserializer.deserialize_str(Visitor)
    }
}

// Only lexical normalization lives here: time validates every calendar/time component.
fn parse(mut input: &str) -> Option<PeriodInstant> {
    input = input.trim_start();
    let sign = if take(&mut input, "-") { -1 } else { 1 };
    let signed = sign < 0 || take(&mut input, "+");
    let year = i32::try_from(number(&mut input, if signed { usize::MAX } else { 4 })?).ok()? * sign;
    literal(&mut input, "-")?;
    let month = Month::try_from(u8::try_from(number(&mut input, 2)?).ok()?).ok()?;
    literal(&mut input, "-")?;
    let day = u8::try_from(number(&mut input, 2)?).ok()?;
    match input.as_bytes().first()? {
        b'T' | b't' | b' ' => input = &input[1..],
        _ => return None,
    }
    let hour = u8::try_from(number(&mut input, 2)?).ok()?;
    literal(&mut input, ":")?;
    let minute = u8::try_from(number(&mut input, 2)?).ok()?;
    literal(&mut input, ":")?;
    let second = u8::try_from(number(&mut input, 2)?).ok()?;
    let mut nanos = 0;
    if take(&mut input, ".") {
        let digits = input.bytes().take_while(u8::is_ascii_digit).count();
        if digits == 0 {
            return None;
        }
        let kept = digits.min(9);
        nanos = input[..kept].parse::<u32>().ok()? * 10_u32.pow(u32::try_from(9 - kept).ok()?);
        input = &input[digits..];
    }
    input = input.trim_start();
    let offset = if input.get(..3).is_some_and(|zone| zone.eq_ignore_ascii_case("UTC")) {
        input = &input[3..];
        UtcOffset::UTC
    } else if take(&mut input, "Z") || take(&mut input, "z") {
        UtcOffset::UTC
    } else {
        let negative = take(&mut input, "-") || take(&mut input, "−");
        if !negative && !take(&mut input, "+") {
            return None;
        }
        let hours = offset_number(&mut input)?;
        input = input.trim_start_matches(|c: char| c == ':' || c.is_whitespace());
        let minutes = offset_number(&mut input)?;
        if hours > 23 || minutes > 59 {
            return None;
        }
        let seconds = i32::from(hours) * 3600 + i32::from(minutes) * 60;
        UtcOffset::from_whole_seconds(if negative { -seconds } else { seconds }).ok()?
    };
    if !input.trim_start().is_empty() || second > 60 {
        return None;
    }
    let date = Date::from_calendar_date(year, month, day).ok()?;
    let time = Time::from_hms_nano(hour, minute, second.min(59), nanos).ok()?;
    let local = date.with_time(time).assume_offset(offset);
    let instant = local.checked_to_offset(UtcOffset::UTC)?;
    if !PeriodInstant::supported(local) || !PeriodInstant::supported(instant) {
        return None;
    }
    Some(PeriodInstant {
        instant,
        leap_second: second == 60,
    })
}

fn number(input: &mut &str, max: usize) -> Option<u32> {
    *input = input.trim_start();
    let digits = input.bytes().take(max).take_while(u8::is_ascii_digit).count();
    if digits == 0 {
        return None;
    }
    let number = input[..digits].parse().ok()?;
    *input = &input[digits..];
    Some(number)
}

fn offset_number(input: &mut &str) -> Option<u8> {
    let digits = input.get(..2)?;
    if !digits.bytes().all(|byte| byte.is_ascii_digit()) {
        return None;
    }
    let number = digits.parse().ok()?;
    *input = &input[2..];
    Some(number)
}

fn literal(input: &mut &str, literal: &str) -> Option<()> {
    *input = input.trim_start();
    take(input, literal).then_some(())
}

fn take(input: &mut &str, prefix: &str) -> bool {
    if let Some(rest) = input.strip_prefix(prefix) {
        *input = rest;
        true
    } else {
        false
    }
}
