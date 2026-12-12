use time::{Date, Month, Time, UtcOffset};

use super::PeriodInstant;

// Only lexical normalization lives here: time validates every calendar/time component.
pub(super) fn parse(mut input: &str) -> Option<PeriodInstant> {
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
