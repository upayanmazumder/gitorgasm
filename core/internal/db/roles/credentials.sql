-- Privileged bootstrap only. Apply before sending credential values; settings
-- are LOCAL so ordinary application SQL logging is unchanged after COMMIT.
SET LOCAL log_statement = 'none';
SET LOCAL log_duration = off;
SET LOCAL log_min_duration_statement = -1;
SET LOCAL log_min_duration_sample = -1;
SET LOCAL log_parameter_max_length = 0;
SET LOCAL log_parameter_max_length_on_error = 0;
SET LOCAL log_error_verbosity = terse;
