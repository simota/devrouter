import { describe, expect, it } from 'vitest';
import { buildComposeSnippet } from './templateSnippet';

describe('buildComposeSnippet', () => {
  it('renders the template service, its UI companion and named volumes', () => {
    const snippet = buildComposeSnippet({
      id: 'postgres',
      name: 'PostgreSQL',
      description: '',
      category: 'database',
      image: 'postgres:16-alpine',
      ports: ['5432:5432'],
      environment: { POSTGRES_USER: 'postgres', POSTGRES_DB: 'devrouter' },
      volumes: ['postgres_data:/var/lib/postgresql/data', './init:/docker-entrypoint-initdb.d'],
      healthCheck: { test: ['CMD-SHELL', 'pg_isready -U postgres'], interval: '10s', retries: 5 },
      ui: { name: 'pgadmin', image: 'dpage/pgadmin4:latest', ports: ['5050:80'] },
    });

    expect(snippet).toBe(`services:
  postgres:
    image: "postgres:16-alpine"
    ports:
      - "5432:5432"
    environment:
      POSTGRES_DB: "devrouter"
      POSTGRES_USER: "postgres"
    volumes:
      - "postgres_data:/var/lib/postgresql/data"
      - "./init:/docker-entrypoint-initdb.d"
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U postgres"]
      interval: "10s"
      retries: 5
  pgadmin:
    image: "dpage/pgadmin4:latest"
    ports:
      - "5050:80"
    depends_on:
      - "postgres"
volumes:
  postgres_data: {}
`);
  });
});
