import { describe, expect, it } from 'vitest';

import type { Operation } from '../../data';
import type { Phase } from '../../draft';
import { currentStep } from '../change-steps';
import type { ChangeStep } from '../types';

// Only the phase name and operation mode decide the step; other fields are irrelevant here.
const phase = (name: Phase['name']) => ({ name }) as Phase;
const op = (mode: Operation['mode']) => ({ mode }) as Operation;

const PHASES: Phase['name'][] = ['editing', 'reviewing', 'submitting', 'uncertain'];

describe('currentStep', () => {
  it.each(PHASES)('maps the %s phase without a request', name => {
    const expected: ChangeStep = name === 'editing' ? 'setup' : 'review';
    expect(currentStep(phase(name), null, undefined)).toBe(expected);
    expect(currentStep(phase(name), null, op('plan'))).toBe(expected);
    expect(currentStep(phase(name), null, op('execute'))).toBe(expected);
  });

  it.each(PHASES)('lets an open request win over the %s phase', name => {
    expect(currentStep(phase(name), 'r1', undefined)).toBe('confirm');
    expect(currentStep(phase(name), 'r1', op('plan'))).toBe('confirm');
    expect(currentStep(phase(name), 'r1', op('execute'))).toBe('progress');
  });
});
