// Print the same four metrics after each load test.
export function handleSummary(data) {
  const metrics = data.metrics;
  const ms = (value) => (value == null ? 'n/a' : `${value.toFixed(1)} ms`);
  const requestRate = metrics.http_reqs?.values.rate;
  const duration = metrics.http_req_duration?.values;
  const errorRate = metrics.http_req_failed?.values.rate;

  const lines = [
    `requests per second  ${requestRate?.toFixed(0) ?? 'n/a'}`,
    `p50                  ${ms(duration?.med)}`,
    `p99                  ${ms(duration?.['p(99)'])}`,
    `errors               ${errorRate == null ? 'n/a' : `${(errorRate * 100).toFixed(2)} %`}`,
  ];
  return { stdout: `\n${lines.join('\n')}\n\n` };
}
