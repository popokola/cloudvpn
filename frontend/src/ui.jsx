import {useState} from 'react';
import * as PopoverPrimitive from '@radix-ui/react-popover';
import {Slot} from '@radix-ui/react-slot';
import {cva} from 'class-variance-authority';
import {clsx} from 'clsx';
import {twMerge} from 'tailwind-merge';
import {Toaster as Sonner} from 'sonner';

function cn(...classes) {
  return twMerge(clsx(classes));
}

const flags = import.meta.glob('./flags/*.svg', {eager: true, query: '?url&no-inline', import: 'default'});

export function CountryFlag({country}) {
  const code = country?.toUpperCase();
  if (!/^[A-Z]{2}$/.test(code ?? '')) return null;
  return <FlagImage key={code} code={code}/>;
}

function FlagImage({code}) {
  const [failed, setFailed] = useState(false);
  const src = flags[`./flags/${code.toLowerCase()}.svg`];
  const emoji = String.fromCodePoint(...Array.from(code, letter => letter.charCodeAt(0) + 127397));
  return <span className="flag" aria-hidden="true">
    {src && !failed ? <img src={src} alt="" width="24" height="18" onError={() => setFailed(true)}/> : emoji}
  </span>;
}

// shadcn/ui New York components adapted to the CloudVPN theme and touch targets.
const buttonVariants = cva(
  'inline-flex min-h-9 items-center justify-center gap-2 rounded-md px-3 py-2 text-center text-sm font-medium no-underline transition-[background-color,color,box-shadow] focus-visible:ring-[3px] focus-visible:ring-ring/40 disabled:pointer-events-none disabled:opacity-50 max-sm:min-h-11',
  {
    variants: {
      variant: {
        primary: 'bg-primary text-primary-foreground shadow-xs hover:bg-primary/90',
        outline: 'border border-border bg-card text-foreground shadow-xs hover:bg-muted',
        ghost: 'text-foreground hover:bg-muted',
        danger: 'border border-border text-destructive hover:bg-destructive/10'
      }
    },
    defaultVariants: {variant: 'outline'}
  }
);

export function Button({variant, className, asChild = false, ...props}) {
  const Component = asChild ? Slot : 'button';
  return <Component data-slot="button" className={cn(buttonVariants({variant}), className)}
    {...(asChild ? {} : {type: 'button'})} {...props}/>;
}

export function ButtonGroup({className, ...props}) {
  return <div role="group" data-slot="button-group" className={cn('inline-flex items-center', className)} {...props}/>;
}

export function Card({className, ...props}) {
  return <section data-slot="card"
    className={cn('rounded-xl border border-border bg-card text-card-foreground shadow-xs', className)} {...props}/>;
}

export function Toaster({theme}) {
  return <Sonner theme={theme} position="bottom-right" closeButton
    containerAriaLabel="Notifications"
    toastOptions={{closeButtonAriaLabel: 'Fermer la notification'}}
    style={{
      '--normal-bg': 'var(--card)',
      '--normal-text': 'var(--card-foreground)',
      '--normal-border': 'var(--border)',
      '--border-radius': '10px'
    }}/>;
}

export function Input({className, ...props}) {
  return <input data-slot="input" className={cn(
    'field shadow-xs transition-[border-color,box-shadow] focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/25 disabled:cursor-not-allowed disabled:opacity-50',
    className
  )} {...props}/>;
}

export function NativeSelect({className, ...props}) {
  return <span data-slot="native-select-wrapper" className="native-select-wrapper">
    <select data-slot="native-select" className={cn('field native-select', className)} {...props}/>
    <span className="native-select-chevron" aria-hidden="true"/>
  </span>;
}

export function Badge({tone, children}) {
  return <span data-slot="badge" className="status-badge inline-flex w-fit items-center rounded-full font-medium"
    data-tone={tone}>{children}</span>;
}

export function Feedback({message, error = false}) {
  if (!message) return null;
  return <p className={cn('hint', error && 'error')} role={error ? 'alert' : 'status'}>{message}</p>;
}

export function Popover({label, trigger, children}) {
  const [open, setOpen] = useState(false);
  return <div className="profile-popover">
    <PopoverPrimitive.Root open={open} onOpenChange={setOpen}>
      <PopoverPrimitive.Trigger data-slot="popover-trigger" type="button" className="profile-button" aria-label={label}>
        {trigger}
      </PopoverPrimitive.Trigger>
      <PopoverPrimitive.Portal>
        <PopoverPrimitive.Content data-slot="popover-content" className="profile-menu" aria-label={label}
          align="end" sideOffset={8} collisionPadding={12}>
          {children(() => setOpen(false))}
        </PopoverPrimitive.Content>
      </PopoverPrimitive.Portal>
    </PopoverPrimitive.Root>
  </div>;
}

export function Table({className, ...props}) {
  return <table data-slot="table" className={cn('w-full caption-bottom text-sm', className)} {...props}/>;
}

export function TableHeader(props) {
  return <thead data-slot="table-header" {...props}/>;
}

export function TableBody(props) {
  return <tbody data-slot="table-body" className="[&_tr:last-child]:border-0" {...props}/>;
}

export function TableRow(props) {
  return <tr data-slot="table-row" className="border-b border-border transition-colors hover:bg-muted/50" {...props}/>;
}

export function TableHead(props) {
  return <th data-slot="table-head" className="px-3 py-2 text-left align-middle font-medium" {...props}/>;
}

export function TableCell(props) {
  return <td data-slot="table-cell" className="px-3 py-3 align-top" {...props}/>;
}

export function Pagination(props) {
  return <nav data-slot="pagination" {...props}/>;
}

export function PaginationContent(props) {
  return <ul data-slot="pagination-content" className="flex items-center gap-1" {...props}/>;
}

export function PaginationItem(props) {
  return <li data-slot="pagination-item" {...props}/>;
}
