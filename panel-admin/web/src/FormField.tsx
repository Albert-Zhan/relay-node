import { useId, cloneElement, type ReactElement, type ReactNode } from "react";
export function Field({
  label,
  hint,
  children,
}: {
  label: string;
  hint?: string;
  children: ReactNode;
}) {
  const id = useId();
  return (
    <label className="field">
      <span id={id}>{label}</span>
      {cloneElement(
        children as ReactElement<{
          "aria-labelledby": string;
          "aria-describedby"?: string;
        }>,
        {
          "aria-labelledby": id,
          "aria-describedby": hint ? `${id}-hint` : undefined,
        },
      )}
      {hint && <small id={`${id}-hint`}>{hint}</small>}
    </label>
  );
}
