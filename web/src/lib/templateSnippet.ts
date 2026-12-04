import type { ServiceTemplate } from '../api/types';

// Builds the docker-compose services a template describes, for the user to
// paste into their stack's Compose file. Only the template's own data is
// used; no devrouter or Traefik labels are added (see README, External
// Compose File, for routing a service through devrouter).

const q = (value: string) => JSON.stringify(value); // a valid YAML double-quoted scalar

function serviceLines(name: string, image: string, opts: {
  ports?: string[];
  environment?: Record<string, string>;
  volumes?: string[];
  healthCheck?: ServiceTemplate['healthCheck'];
  dependsOn?: string;
}): string[] {
  const lines = [`  ${name}:`, `    image: ${q(image)}`];
  if (opts.ports?.length) {
    lines.push('    ports:', ...opts.ports.map((p) => `      - ${q(p)}`));
  }
  const env = Object.entries(opts.environment ?? {}).sort(([a], [b]) => a.localeCompare(b));
  if (env.length) {
    lines.push('    environment:', ...env.map(([k, v]) => `      ${k}: ${q(v)}`));
  }
  if (opts.volumes?.length) {
    lines.push('    volumes:', ...opts.volumes.map((v) => `      - ${q(v)}`));
  }
  const hc = opts.healthCheck;
  if (hc?.test?.length) {
    lines.push('    healthcheck:', `      test: [${hc.test.map(q).join(', ')}]`);
    if (hc.interval) lines.push(`      interval: ${q(hc.interval)}`);
    if (hc.timeout) lines.push(`      timeout: ${q(hc.timeout)}`);
    if (hc.retries) lines.push(`      retries: ${hc.retries}`);
  }
  if (opts.dependsOn) {
    lines.push('    depends_on:', `      - ${q(opts.dependsOn)}`);
  }
  return lines;
}

/** Named volumes ("name:/path") need a top-level declaration; host paths do not. */
function namedVolumes(volumes: string[] = []): string[] {
  return volumes
    .map((v) => v.split(':')[0])
    .filter((source) => source && !source.startsWith('.') && !source.startsWith('/') && !source.startsWith('~'));
}

export function buildComposeSnippet(template: ServiceTemplate): string {
  const lines = ['services:', ...serviceLines(template.id, template.image, template)];
  if (template.ui) {
    lines.push(...serviceLines(template.ui.name, template.ui.image, { ...template.ui, dependsOn: template.id }));
  }
  const volumes = namedVolumes(template.volumes);
  if (volumes.length) {
    lines.push('volumes:', ...volumes.map((v) => `  ${v}: {}`));
  }
  return lines.join('\n') + '\n';
}
