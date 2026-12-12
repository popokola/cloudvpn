// Adapted from the shadcn/ui New York registry for CloudVPN’s CSS variables.
import * as TabsPrimitive from '@radix-ui/react-tabs';
import * as ProgressPrimitive from '@radix-ui/react-progress';

export function Tabs(props) {
  return <TabsPrimitive.Root data-slot="tabs" {...props}/>;
}
export function TabsList(props) {
  return <TabsPrimitive.List data-slot="tabs-list" {...props}/>;
}
export function TabsTrigger(props) {
  return <TabsPrimitive.Trigger data-slot="tabs-trigger" {...props}/>;
}
export function TabsContent(props) {
  return <TabsPrimitive.Content data-slot="tabs-content" {...props}/>;
}
export function Card(props) {
  return <section data-slot="card" {...props}/>;
}
export function CardTitle(props) {
  return <h2 data-slot="card-title" {...props}/>;
}
export function Progress({value, ...props}) {
  return <ProgressPrimitive.Root data-slot="progress" value={value} {...props}>
    <ProgressPrimitive.Indicator data-slot="progress-indicator" style={{transform: `translateX(-${100 - (value || 0)}%)`}}/>
  </ProgressPrimitive.Root>;
}
