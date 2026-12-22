import { describe, expect, it } from 'vitest';
import {
  applicationKeywordFromSelector,
  javaArtifactFromCommandLine,
  matchesSearchFields,
  preferredInstanceEndpoint,
  instanceEndpointsTooltip,
  normalizeRepositoryBinding,
  preserveConfiguredValue,
  runtimeIcon,
  slugify
} from './projectTypes';

describe('topology endpoint summary', () => {
  it('prefers IPv4 or domain within the first non-empty instance without mutating groups', () => {
    for (const endpoint of [
      '10.0.0.1:8080',
      'api.example:8080',
      'https://api.example/v1'
    ]) {
      const instances = [
        {
          name: 'first',
          endpoints: ['[2001:db8::1]:8080', endpoint],
          endpoints_pending: false
        },
        { name: 'second', endpoints: ['10.0.0.2:80'], endpoints_pending: false }
      ];
      expect(preferredInstanceEndpoint(instances)).toBe(endpoint);
      expect(instances[0].endpoints[0]).toBe('[2001:db8::1]:8080');
      expect(instanceEndpointsTooltip(instances)).toContain(
        'first' + String.fromCharCode(10) + '  [2001:db8::1]:8080'
      );
      expect(instanceEndpointsTooltip(instances)).toContain('second');
    }
  });
  it('handles IPv6-only, empty and pending instances', () => {
    expect(
      preferredInstanceEndpoint([
        { name: 'v6', endpoints: ['[::1]:80'], endpoints_pending: false }
      ])
    ).toBe('[::1]:80');
    expect(preferredInstanceEndpoint([])).toBe('—');
    const pending = [
      { name: 'pending', endpoints: [], endpoints_pending: true }
    ];
    expect(preferredInstanceEndpoint(pending)).toBe('获取中…');
    expect(instanceEndpointsTooltip(pending)).toContain('正在获取端点');
    expect(
      instanceEndpointsTooltip([{ ...pending[0], endpoints_pending: false }])
    ).toContain('未发现端点');
  });
});

describe('application edit fields', () => {
  it('uses fixed icons for each application runtime', () => {
    expect(runtimeIcon('virtual_machine')).toBe('lucide:Server');
    expect(runtimeIcon('containerized')).toBe('lucide:Container');
    expect(runtimeIcon('cloud_native')).toBe('lucide:ShipWheel');
    expect(runtimeIcon('legacy')).toBe('lucide:Server');
  });

  it('generates a stable identifier without adding uniqueness suffixes', () => {
    expect(slugify('Payments API')).toBe('payments-api');
    expect(slugify('付款服务')).toBe('application');
    expect(slugify('付款服务')).toBe(slugify('付款服务'));
  });

  it('restores the runtime-specific initial search keyword', () => {
    expect(
      applicationKeywordFromSelector('virtual_machine', {
        process_command_line: 'java -jar /srv/orders.jar'
      })
    ).toBe('java');
    expect(
      applicationKeywordFromSelector('containerized', {
        container_name: 'orders-api'
      })
    ).toBe('orders-api');
    expect(applicationKeywordFromSelector('cloud_native', {})).toBe('');
  });

  it('keeps configured values when switching edit candidates', () => {
    expect(preserveConfiguredValue('orders-api', 'billing-api')).toBe(
      'orders-api'
    );
    expect(preserveConfiguredValue('  ', 'billing-api')).toBe('billing-api');
  });

  it('extracts the Java jar filename without changing the process identity', () => {
    expect(
      javaArtifactFromCommandLine(
        'java -jar /srv/apps/orders-api.jar --port 8080'
      )
    ).toBe('orders-api.jar');
    expect(
      javaArtifactFromCommandLine('java -jar "C:\\apps\\billing worker.jar"')
    ).toBe('billing worker.jar');
    expect(javaArtifactFromCommandLine('java com.example.Main')).toBe('');
  });

  it('maps legacy repository revisions to branch or commit ID fields', () => {
    expect(
      normalizeRepositoryBinding({
        directory: 'services/orders',
        revision: 'main'
      })
    ).toEqual({ directory: 'services/orders', branch: 'main' });
    expect(normalizeRepositoryBinding({ revision: 'a1b2c3d4' })).toEqual({
      commit_id: 'a1b2c3d4'
    });
    expect(
      normalizeRepositoryBinding({ revision: 'main', branch: 'release' })
    ).toEqual({ branch: 'release' });
  });
});

describe('application search', () => {
  const searchable = {
    name: 'Orders API',
    id: 'orders-api',
    runtime: 'Host virtual_machine',
    status: 'healthy',
    label: 'team=payments'
  };

  it('combines field filters and free text without matching missing fields', () => {
    expect(
      matchesSearchFields(searchable, 'payments', {
        name: 'orders',
        runtime: 'host'
      })
    ).toBe(true);
    expect(matchesSearchFields(searchable, '', { status: 'failed' })).toBe(
      false
    );
    expect(matchesSearchFields(searchable, 'payments', { id: 'billing' })).toBe(
      false
    );
  });
});
