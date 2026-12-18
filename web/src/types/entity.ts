import type { MenuResponse } from "#/contracts/access";
import type { UserResponse } from "#/contracts/account";
import type { RelationItem } from "#/contracts/common";
import type { BasicStatus, PermissionType } from "./enum";

export type UserInfo = Omit<UserResponse, "roles" | "permissions" | "menu" | "status"> & {
	password?: string;
	roles?: Role[];
	status?: BasicStatus | number;
	permissions?: Permission[];
	menu?: MenuTree[];
};

export interface Permission_Old {
	id: string;
	parentId: string;
	name: string;
	label: string;
	type: PermissionType;
	route: string;
	status?: BasicStatus;
	order?: number;
	icon?: string;
	component?: string;
	hide?: boolean;
	hideTab?: boolean;
	frameSrc?: URL;
	newFeature?: boolean;
	children?: Permission_Old[];
}

export interface Role_Old {
	id: string;
	name: string;
	code: string;
	status: BasicStatus;
	order?: number;
	desc?: string;
	permission?: Permission_Old[];
}

export interface CommonOptions {
	status?: BasicStatus | number;
	desc?: string | null;
	createdAt?: string;
	updatedAt?: string;
}
export interface User extends CommonOptions {
	id: string; // uuid
	username: string;
	password: string;
	email: string;
	phone?: string;
	avatar?: string;
}

export type Role = Omit<RelationItem, "status"> & {
	status?: BasicStatus | number;
};

export type Permission = Omit<RelationItem, "status"> & {
	status?: BasicStatus | number;
};

export interface Menu extends CommonOptions, MenuMetaInfo {
	id: string; // uuid
	parentId: string | null;
	name: string;
	code: string;
	order?: number;
	type: PermissionType | number;
}

export type MenuMetaInfo = {
	path?: string | null;
	icon?: string | React.ReactNode | null;
	caption?: string | null;
	info?: React.ReactNode;
	disabled?: boolean;
	auth?: string[];
	hidden?: boolean;
	externalLink?: string | URL | null;
	component?: string | null;
};

export type MenuTree = Omit<MenuResponse, "children"> &
	MenuMetaInfo & {
		children?: MenuTree[];
	};
