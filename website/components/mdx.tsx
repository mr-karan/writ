import defaultMdxComponents from 'fumadocs-ui/mdx';
import type { MDXComponents } from 'mdx/types';
import type { ComponentProps } from 'react';

const DefaultH2 = defaultMdxComponents.h2;

export function getMDXComponents(
  components?: MDXComponents,
  options?: { hubAliases?: Record<string, string> },
): MDXComponents {
  const hubAliases = options?.hubAliases;
  if (!hubAliases) {
    return { ...defaultMdxComponents, ...components };
  }

  return {
    ...defaultMdxComponents,
    h2: function HubH2({ children, ...props }: ComponentProps<'h2'>) {
      const alias = typeof props.id === 'string' ? hubAliases[props.id] : undefined;
      return (
        <DefaultH2 {...props}>
          {alias ? <span id={alias} className="anchor-alias" aria-hidden="true" /> : null}
          {children}
        </DefaultH2>
      );
    },
    ...components,
  };
}
