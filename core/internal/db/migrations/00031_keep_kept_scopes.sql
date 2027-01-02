-- +goose Up
-- A repository of a pass that kept scopes may only be checkpointed with those scopes or reset to skipped,
-- and published only by a statement that declares it honours them, so an earlier release cannot drop them.
-- +goose StatementBegin
CREATE FUNCTION public.keep_kept_scopes() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.phase <> 'skipped' AND NOT COALESCE((NEW.nested_state->'kept_scopes') @> (OLD.nested_state->'kept_scopes'), false) THEN
        RAISE EXCEPTION 'checkpoint of run % repository % drops its kept scopes', OLD.run_id, OLD.repository_id
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    IF OLD.published_at IS NULL AND NEW.published_at IS NOT NULL
        AND current_setting('gitorgasm.kept_scopes', true) IS DISTINCT FROM 'honoured' THEN
        RAISE EXCEPTION 'publication of run % repository % ignores its kept scopes', OLD.run_id, OLD.repository_id
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER keep_kept_scopes
BEFORE UPDATE OF nested_state, published_at ON public.contribution_run_repositories
FOR EACH ROW WHEN (jsonb_typeof(OLD.nested_state->'kept_scopes') = 'array' AND jsonb_array_length(OLD.nested_state->'kept_scopes') > 0)
EXECUTE FUNCTION public.keep_kept_scopes();

-- +goose Down
DROP TRIGGER keep_kept_scopes ON public.contribution_run_repositories;
DROP FUNCTION public.keep_kept_scopes();
