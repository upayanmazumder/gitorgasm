import { SIGN_IN_WITH_GITHUB } from '@/components/common';
import {
  Button,
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  LinkButton,
} from '@/components/ui';
import { routes } from '@/lib/routes';

interface Props {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  returnTo?: string;
}

export function SignInDialog({ open, onOpenChange, returnTo }: Props) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Sign in to Gitorgasm</DialogTitle>
          <DialogDescription>
            Sign in with GitHub to see organizations that use Gitorgasm. Public organization data
            stays visible without signing in.
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <DialogClose render={<Button variant="outline" />}>Cancel</DialogClose>
          <LinkButton native href={routes.auth.login(returnTo)}>
            {SIGN_IN_WITH_GITHUB}
          </LinkButton>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
