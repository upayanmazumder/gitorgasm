import type { Capability } from '../data';
import { RequestEditor } from '../editor';
import { OperationProgress } from '../progress';
import { RequestReview } from '../review';
import type { PeopleWorkspaceState } from './use-people-workspace';

interface Props {
  login: string;
  capability: Capability;
  workspace: PeopleWorkspaceState;
}

export function ChangeStepContent({ login, capability, workspace }: Props) {
  const { state, receipt, operation, register, focus, dispatch } = workspace;
  const { phase, draft } = state;
  // Review again replaces the whole draft, so it needs an empty editor.
  const reviewAgainHelp =
    phase.name !== 'editing'
      ? 'Finish or edit your current change first.'
      : draft.people.length > 0
        ? 'Clear the people in your current change first.'
        : null;

  if (receipt !== null) {
    return (
      <OperationProgress
        key={receipt}
        login={login}
        receipt={receipt}
        query={operation}
        reviewAgainHelp={reviewAgainHelp}
        onReviewAgain={workspace.reviewAgain}
        onClose={workspace.closeProgress}
        register={register}
        onOpen={workspace.openReceipt}
        onCheckRecent={workspace.checkRecent}
      />
    );
  }

  return (
    <section aria-labelledby="people-request-heading" className="space-y-6">
      <h3 id="people-request-heading" tabIndex={-1} ref={register('request')}>
        {phase.name === 'editing' ? 'New request' : 'Review request'}
      </h3>
      {phase.name === 'editing' ? (
        <RequestEditor
          login={login}
          capability={capability}
          draft={draft}
          errors={phase.errors}
          dispatch={dispatch}
          onReview={workspace.review}
          focus={focus}
          register={register}
        />
      ) : (
        <RequestReview
          org={login}
          phase={phase}
          register={register}
          onAcknowledge={value => dispatch({ type: 'acknowledge', value })}
          onConfirm={workspace.confirm}
          onEdit={workspace.backToEditor}
          onResend={workspace.resend}
          onCheckRecent={workspace.checkRecent}
        />
      )}
    </section>
  );
}
