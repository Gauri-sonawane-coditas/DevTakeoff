import type { ComponentProps, ReactNode } from 'react';
import { useInRouterContext, useNavigate } from 'react-router-dom';
import { Button, Tooltip, TooltipContent, TooltipTrigger, toast } from '@coditas-ai/sunset-ui';
import { READ_ONLY_MESSAGE } from '../api/client';
import { INSTALL_HREF } from '../lib/links';

type ButtonVariant = ComponentProps<typeof Button>['variant'];

interface GuardedButtonProps {
  /** When set, the button looks unavailable, explains why in a tooltip, and on click. */
  disabledReason?: string;
  onClick?: () => void;
  type?: 'button' | 'submit';
  form?: string;
  disabled?: boolean;
  children: ReactNode;
  variant?: ButtonVariant;
  size?: 'small';
  square?: boolean;
  'aria-label'?: string;
  loading?: boolean;
  /** Tooltip shown when the button is available (e.g. for icon-only buttons). */
  tooltip?: string;
}

/** Navigate to the install section (client-side when inside the router). */
function useGoToInstall(): () => void {
  const inRouter = useInRouterContext();
  // inRouter never changes for a mounted tree, so the hook order is stable.
  const navigate = inRouter ? useNavigate() : null;
  return () => {
    if (navigate) navigate(INSTALL_HREF);
    else window.location.assign(INSTALL_HREF);
  };
}

/**
 * Explain a blocked action in a toast. Read-only demo reasons carry an
 * "How to install" action that opens /how-it-works#install.
 */
export function useExplainBlocked(): (reason: string) => void {
  const goToInstall = useGoToInstall();
  return (reason: string) => {
    if (reason === READ_ONLY_MESSAGE) toast.info(reason, { action: { label: 'How to install', onClick: goToInstall } });
    else toast.info(reason);
  };
}

/**
 * A button that can be unavailable with a reason. Uses Sunset's `unavailable`
 * (still focusable, so the tooltip shows on hover and keyboard focus).
 */
export function GuardedButton({ disabledReason, onClick, children, variant, size, square, loading, type, form, disabled, tooltip, ...rest }: GuardedButtonProps) {
  const explain = useExplainBlocked();
  if (!disabledReason) {
    const button = (
      <Button
        variant={variant}
        size={size}
        square={square}
        loading={loading}
        onClick={onClick}
        type={type}
        form={form}
        disabled={disabled}
        aria-label={rest['aria-label']}
      >
        {children}
      </Button>
    );
    if (!tooltip) return button;
    return (
      <Tooltip>
        <TooltipTrigger>{button}</TooltipTrigger>
        <TooltipContent>{tooltip}</TooltipContent>
      </Tooltip>
    );
  }
  return (
    <Tooltip>
      <TooltipTrigger>
        <Button
          variant={variant}
          size={size}
          square={square}
          unavailable
          aria-label={rest['aria-label']}
          onClick={() => explain(disabledReason)}
        >
          {children}
        </Button>
      </TooltipTrigger>
      <TooltipContent>{disabledReason}</TooltipContent>
    </Tooltip>
  );
}

/**
 * Wrap a control that is disabled for a reason (a Switch, a select…) so the
 * reason shows in a tooltip on hover/focus. Renders children unchanged when
 * there is no reason.
 */
export function ReasonTooltip({ reason, children }: { reason?: string; children: ReactNode }) {
  if (!reason) return <>{children}</>;
  return (
    <Tooltip>
      <TooltipTrigger>
        <span tabIndex={0} aria-label={reason}>
          {children}
        </span>
      </TooltipTrigger>
      <TooltipContent>{reason}</TooltipContent>
    </Tooltip>
  );
}
