// @vitest-environment jsdom
import { render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import Workload from './Workload.tsx';

it('shows the job share of reported process CPU with incomplete coverage', () => {
  render(<Workload data={{
    lines: 4096, partial: true, runtimeSamples: 12, elapsedMs: 720000, workerCpuMs: 1000,
    maxRssMiB: 125, maxLagMs: 50, jobs: 3, jobCpuMs: 3000, jobWallMs: 6000, jobPeakMiB: 85,
    maxJobCpuMs: 2000, queueSamples: 1, maxQueueMs: 80, http: 2, errors: 1, timed: 0, maxResponseMs: 0,
  }} />);
  expect(screen.getByText(/Child CPU .*75%/)).toBeTruthy();
  expect(screen.getByText(/scan reached its limit/)).toBeTruthy();
  expect(screen.getByText(/No duration recorded/)).toBeTruthy();
  expect(screen.getByText(/80 ms maximum/)).toBeTruthy();
});
