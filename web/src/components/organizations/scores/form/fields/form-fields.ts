import type { FormFieldsProps } from './types';

export function textField(
  { form, set }: FormFieldsProps,
  key: 'search' | 'repository' | 'userId' | 'kinds'
) {
  return {
    value: form[key],
    onChange: (event: { target: { value: string } }) => set(key, event.target.value),
  };
}
