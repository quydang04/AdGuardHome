import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import classNames from 'classnames';

import './CustomDropdownSelect.css';

export interface CustomDropdownOption<T extends string = string> {
    value: T;
    label: string;
}

interface CustomDropdownSelectProps<T extends string = string> {
    id?: string;
    value: T;
    options: CustomDropdownOption<T>[];
    onChange: (value: T) => void;
    className?: string;
    disabled?: boolean;
}

export const CustomDropdownSelect = <T extends string = string>({
    id,
    value,
    options,
    onChange,
    className,
    disabled = false,
}: CustomDropdownSelectProps<T>) => {
    const [isOpen, setIsOpen] = useState(false);
    const [menuStyle, setMenuStyle] = useState<React.CSSProperties>({});
    const wrapRef = useRef<HTMLDivElement>(null);
    const triggerRef = useRef<HTMLButtonElement>(null);
    const menuRef = useRef<HTMLDivElement>(null);

    const activeOption = options.find((opt) => opt.value === value) || options[0];

    const updatePosition = useCallback(() => {
        if (!triggerRef.current || typeof window === 'undefined') {
            return;
        }
        const rect = triggerRef.current.getBoundingClientRect();
        const margin = 12;
        const gap = 6;
        const spaceBelow = window.innerHeight - rect.bottom - margin;
        const spaceAbove = rect.top - margin;
        const openUpward = spaceBelow < 220 && spaceAbove > spaceBelow;
        const maxHeight = Math.min(280, Math.max(120, openUpward ? spaceAbove : spaceBelow));

        if (openUpward) {
            setMenuStyle({
                position: 'fixed',
                left: rect.left,
                width: rect.width,
                bottom: window.innerHeight - rect.top + gap,
                top: 'auto',
                right: 'auto',
                maxHeight,
                zIndex: 9999,
            });
        } else {
            setMenuStyle({
                position: 'fixed',
                left: rect.left,
                width: rect.width,
                top: rect.bottom + gap,
                bottom: 'auto',
                right: 'auto',
                maxHeight,
                zIndex: 9999,
            });
        }
    }, []);

    useLayoutEffect(() => {
        if (!isOpen) {
            return undefined;
        }
        updatePosition();

        const handleReposition = (e: Event) => {
            if (menuRef.current && e.target instanceof Node && menuRef.current.contains(e.target)) {
                return;
            }
            updatePosition();
        };

        window.addEventListener('resize', handleReposition);
        window.addEventListener('scroll', handleReposition, true);

        return () => {
            window.removeEventListener('resize', handleReposition);
            window.removeEventListener('scroll', handleReposition, true);
        };
    }, [isOpen, updatePosition]);

    useEffect(() => {
        if (!isOpen) {
            return undefined;
        }

        const handlePointerDown = (e: Event) => {
            const target = e.target as Node;
            const insideTrigger = wrapRef.current && wrapRef.current.contains(target);
            const insideMenu = menuRef.current && menuRef.current.contains(target);
            if (!insideTrigger && !insideMenu) {
                setIsOpen(false);
            }
        };

        const handleKeyDown = (e: KeyboardEvent) => {
            if (e.key === 'Escape') {
                setIsOpen(false);
            }
        };

        document.addEventListener('pointerdown', handlePointerDown);
        document.addEventListener('keydown', handleKeyDown);

        return () => {
            document.removeEventListener('pointerdown', handlePointerDown);
            document.removeEventListener('keydown', handleKeyDown);
        };
    }, [isOpen]);

    const menuNode = isOpen ? (
        <div ref={menuRef} className="custom-dd-select__menu" role="listbox" style={menuStyle}>
            {options.map((opt) => {
                const isSelected = opt.value === value;
                return (
                    <button
                        key={opt.value}
                        type="button"
                        role="option"
                        aria-selected={isSelected}
                        className={classNames('custom-dd-select__option', {
                            'custom-dd-select__option--active': isSelected,
                        })}
                        onClick={() => {
                            setIsOpen(false);
                            if (opt.value !== value) {
                                onChange(opt.value);
                            }
                        }}>
                        <span className="custom-dd-select__option-label">{opt.label}</span>
                        {isSelected && (
                            <svg
                                width="16"
                                height="16"
                                viewBox="0 0 24 24"
                                fill="none"
                                stroke="currentColor"
                                strokeWidth="2.5"
                                strokeLinecap="round"
                                strokeLinejoin="round"
                                className="custom-dd-select__check">
                                <polyline points="20 6 9 17 4 12" />
                            </svg>
                        )}
                    </button>
                );
            })}
        </div>
    ) : null;

    return (
        <div ref={wrapRef} className={classNames('custom-dd-select', className)}>
            <button
                ref={triggerRef}
                id={id}
                type="button"
                disabled={disabled}
                aria-haspopup="listbox"
                aria-expanded={isOpen}
                className={classNames('custom-dd-select__trigger', {
                    'custom-dd-select__trigger--open': isOpen,
                })}
                onClick={() => setIsOpen((prev) => !prev)}>
                <span className="custom-dd-select__value">{activeOption?.label || value}</span>
                <svg
                    width="15"
                    height="15"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    strokeWidth="2.2"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                    className={classNames('custom-dd-select__chevron', {
                        'custom-dd-select__chevron--open': isOpen,
                    })}>
                    <polyline points="6 9 12 15 18 9" />
                </svg>
            </button>

            {menuNode && (typeof document !== 'undefined' ? createPortal(menuNode, document.body) : menuNode)}
        </div>
    );
};

export default CustomDropdownSelect;
