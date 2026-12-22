import { forwardRef, type InputHTMLAttributes } from 'react';
export const Input = forwardRef<HTMLInputElement, InputHTMLAttributes<HTMLInputElement>>(({className = '', ...props}, ref) =>
 <input ref={ref} className={`field ${className}`} {...props}/>);
Input.displayName = 'HarnessInput';
