import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar';

interface Props {
  login: string;
  src?: string | null;
  size?: 'sm' | 'md';
}

export function UserAvatar({ login, src, size = 'md' }: Props) {
  return (
    <Avatar size={size === 'sm' ? 'sm' : 'default'} aria-hidden="true">
      {src && <AvatarImage src={src} alt="" />}
      <AvatarFallback className="bg-sidebar-primary font-semibold text-sidebar-primary-foreground">
        {login.slice(0, 2).toUpperCase()}
      </AvatarFallback>
    </Avatar>
  );
}
