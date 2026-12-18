import type {
	AuthResponse,
	CreateUserInput,
	CurrentUserProfile,
	CurrentUserQuery,
	CurrentUserResponse,
	CurrentUserWithAccess,
	LoginInput,
	RegisterInput,
	RequestPasswordResetCodeInput,
	ResetPasswordByEmailInput,
	TokenResponse,
	UpdateProfileInput,
	UpdateUserInput,
	UserResponse,
} from "#/contracts/account";
import type { PaginatedResponse, PaginationParams as SharedPaginationParams } from "#/contracts/common";
import apiClient from "../apiClient";

export type SignInReq = LoginInput;
export type SignUpReq = RegisterInput;
export type SignInRes = AuthResponse;
export type SignUpRes = UserResponse;
export type PaginationParams = SharedPaginationParams;
export type PaginatedRes<T> = PaginatedResponse<T>;
export type CreateUserReq = CreateUserInput;
export type UpdateUserReq = UpdateUserInput;
export type UpdateProfileReq = UpdateProfileInput;

export enum UserApi {
	SignIn = "/auth/login",
	SignUp = "/auth/signup",
	Logout = "/auth/logout",
	Refresh = "/auth/refresh",
	Profile = "/auth/me",
	Users = "/users",
	ChangePassword = "/auth/password",
	RequestPasswordResetCode = "/auth/password-reset/code",
	ResetPasswordByEmail = "/auth/password-reset",
}

const signin = (data: SignInReq) => apiClient.post<SignInRes>({ url: UserApi.SignIn, data });
const signup = (data: SignUpReq) => apiClient.post<SignUpRes>({ url: UserApi.SignUp, data });
const refresh = () => apiClient.post<TokenResponse>({ url: UserApi.Refresh });
const logout = () => apiClient.post({ url: UserApi.Logout });
const requestPasswordResetCode = (data: RequestPasswordResetCodeInput) =>
	apiClient.post<null>({ url: UserApi.RequestPasswordResetCode, data, silent: true });
const resetPasswordByEmail = (data: ResetPasswordByEmailInput) =>
	apiClient.post<null>({ url: UserApi.ResetPasswordByEmail, data, silent: true });

function getProfile(params: { includeAccess: true }): Promise<CurrentUserWithAccess>;
function getProfile(params?: { includeAccess?: false }): Promise<CurrentUserProfile>;
function getProfile(params?: Partial<CurrentUserQuery>): Promise<CurrentUserResponse>;
function getProfile(params?: Partial<CurrentUserQuery>): Promise<CurrentUserResponse> {
	return apiClient.get<CurrentUserResponse>({ url: UserApi.Profile, params });
}

const updateProfile = (data: UpdateProfileReq) => apiClient.put<UserResponse>({ url: UserApi.Profile, data });
const findById = (id: string) => apiClient.get<UserResponse>({ url: `${UserApi.Users}/${id}` });

const list = (params?: PaginationParams) => apiClient.get<PaginatedRes<UserResponse>>({ url: UserApi.Users, params });
const create = (data: CreateUserReq) => apiClient.post<UserResponse>({ url: UserApi.Users, data });
const update = (id: string, data: UpdateUserReq) =>
	apiClient.put<UserResponse>({ url: `${UserApi.Users}/${id}`, data });
const remove = (id: string) => apiClient.delete({ url: `${UserApi.Users}/${id}` });
const changePassword = (data: { oldPassword: string; password: string }) =>
	apiClient.put<void>({ url: UserApi.ChangePassword, data });
const resetPassword = (id: string, data: { password: string }) =>
	apiClient.put<void>({ url: `${UserApi.Users}/${id}/password`, data });

export default {
	signin,
	signup,
	findById,
	getProfile,
	updateProfile,
	refresh,
	logout,
	list,
	create,
	update,
	remove,
	changePassword,
	resetPassword,
	requestPasswordResetCode,
	resetPasswordByEmail,
};
